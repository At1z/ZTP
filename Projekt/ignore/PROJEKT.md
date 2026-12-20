# Skaner bezpieczeństwa IaC: podsumowanie projektu

Cel: ocena **4.0**. Język: **Go**. Wymagania: `WYMAGANIA.md`.

## Idea
Aplikacja przyjmuje pliki Infrastructure as Code (na start Terraform `.tf`), sprawdza je prostymi regułami bezpieczeństwa i zarządza wynikami: deduplikacja, triage (zmiana statusu), bramka jakości dla CI. Sednem projektu jest zarządzanie znaleziskami, a nie parsowanie, więc skaner jest świadomie prosty.

Rozszerzalność (OCP): nowy format IaC, np. Kubernetes YAML, to nowa implementacja portu `Parser`, bez zmian w regułach ani w reszcie systemu.

## Moduły
| Moduł | Rola | Złożoność |
|---|---|---|
| `gateway` ✅ | Jedyne wejście REST: reverse proxy (`httputil.ReverseProxy`), weryfikacja JWT, tożsamość przekazywana modułom w nagłówkach `X-User-*` | Prosta (infrastruktura) |
| `auth` ✅ | Rejestracja i logowanie (JWT), RBAC: role → uprawnienia, API do zarządzania rolami i uprawnieniami (`iam:manage`) | Uproszczona: warstwy domain / app / adaptery |
| `scanning` ✅ | Przyjmuje skan, parsuje, uruchamia reguły, publikuje `ScanCompleted` przez outbox | Średnia: potok parser → reguły, porty i adaptery |
| `findings` (**rdzeń**) ✅ | Cykl życia znaleziska, deduplikacja, triage, serwer MCP (drugi adapter wejściowy) | Pełna domena |
| `policy` ✅ | Bramka jakości, werdykt PASS/FAIL/PENDING. **Bezstanowa**: progi w konfiguracji (env), bez bazy | Prosta: domena + port `Findings` + adapter REST |

Każdy moduł ma osobny folder, własny model i kontrakt. Jeden Postgres, osobny schemat dla modułów ze stanem (`auth`, `scanning`, `findings`), brak odczytów między schematami.

### Struktura repozytorium
Jeden moduł Go, jeden `docker-compose.yml`, start jednym poleceniem `make up`:
```
cmd/<usługa>/main.go        # gateway, auth, scanning, findings, policy
internal/<moduł>/
  domain/                   # model i reguły (bez pgx, chi, net/http)
  app/                      # przypadki użycia + porty (np. Store)
  postgres/                 # adapter bazy + migrations/*.sql
  httpapi/                  # adapter REST: router.go + plik na zasób
internal/platform/          # wspólne: błędy → HTTP, JWT, tożsamość, migracje, serwer (DRY)
test/unit/...               # testy jednostkowe (struktura jak w internal/)
test/integration/...        # testy na prawdziwym Postgresie (testcontainers)
docs/STATUS.md              # stan prac, wczytywany przez CLAUDE.md
```

## Skanowanie
```
plik .tf -> Parser -> []Resource -> Rule.Check(resource) -> []Violation -> Finding
```
- `Resource{Type, Name, File, Line, Body}` (`Address()` = `typ.nazwa`), `Body{Attributes, Blocks}`: wspólny model niezależny od formatu. `Value` jest znana (string, bool, liczba, lista, obiekt) albo `Unknown` (zmienna, odwołanie, funkcja).
- `Parser` (port w `app`): `Supports`, `Parse`. Adapter `internal/scanning/terraform` na `hashicorp/hcl/v2`, bez kontekstu ewaluacji; `null` = atrybut nieustawiony.
- `Rule` (interfejs): `ID`, `Severity`, `Check`. Reguła nigdy nie zgłasza wartości `Unknown`. **20 reguł** (od sesji 4; wcześniej 4), katalog `DefaultRules` w `internal/scanning/domain/rules.go`, reguły w `rules_<obszar>.go` (pełna tabela w `internal/scanning/README.md`):
  - storage: `S3_PUBLIC_ACL` (CRITICAL), `S3_PUBLIC_ACCESS_BLOCK_DISABLED` (HIGH), `S3_VERSIONING_DISABLED` (LOW),
  - network: `SG_OPEN_TO_WORLD` (HIGH), `SUBNET_PUBLIC_IP_ON_LAUNCH`, `LB_PLAIN_HTTP`, `LB_OUTDATED_TLS`, `CLOUDFRONT_ALLOWS_HTTP` (MEDIUM),
  - database: `RDS_PUBLICLY_ACCESSIBLE`, `RDS_HARDCODED_PASSWORD` (HIGH), `RDS_UNENCRYPTED`, `RDS_NO_BACKUP` (MEDIUM),
  - compute: `EKS_PUBLIC_ENDPOINT` (HIGH), `EBS_UNENCRYPTED`, `EC2_IMDSV1` (MEDIUM), `EC2_PUBLIC_IP` (LOW),
  - access: `IAM_ADMIN_POLICY` (CRITICAL), `LAMBDA_URL_NO_AUTH` (HIGH),
  - audit: `KMS_KEY_ROTATION_DISABLED`, `CLOUDTRAIL_LOG_VALIDATION_DISABLED` (MEDIUM).
- Każda reguła sprawdza jeden zasób. Brak atrybutu jest naruszeniem tylko wtedy, gdy AWS domyślnie wyłącza ochronę. `examples/catalog/main.tf` łamie każdą regułę raz (test integracyjny).
- Każda reguła ma test pozytywny i negatywny (wymaganie 3.0).
- `fingerprint = sha256(ruleID, file, resource.Address)`, liczony w `findings` (deduplikacja to jego odpowiedzialność), unikalny w ramach repozytorium. Zmiana nazwy pliku daje nowe znalezisko (świadome uproszczenie).
- **Założenie: skan zawsze obejmuje całe repozytorium.** Na tym opiera się automatyczne `resolved`.
- Poza zakresem: zmienne, moduły Terraform, `terraform plan`, wywoływanie Trivy/Checkova.

## Pojęcia
- **Violation**: jednorazowy wynik jednego skanu.
- **Finding**: trwały obiekt między skanami (status, wersja, first/last seen), któremu zmienia się status.
- **Policy**: progi decydujące, czy skan przechodzi (domyślnie 0 nierozwiązanych CRITICAL i 0 HIGH; nierozwiązane = `open` + `acknowledged`, zaakceptowane ryzyko się nie liczy, MEDIUM i LOW nie blokują).

## Reguły domenowe (`findings`)

### Przejścia stanów
| Z | Do | Kto | Warunek |
|---|---|---|---|
| `open` | `acknowledged` | analityk | — |
| `open`, `acknowledged` | `accepted_risk` | analityk / zatwierdzający | Uzasadnienie i data wygaśnięcia w przyszłości. **CRITICAL tylko z uprawnieniem `findings:accept-critical` (rola `approver`)** |
| `accepted_risk` | `open` | analityk / zatwierdzający | Ręczne odwołanie akceptacji |
| `open`, `acknowledged`, `accepted_risk` | `resolved` | **tylko system** | Znaleziska nie ma w kolejnym (pełnym) skanie repozytorium |
| `resolved` | `open` | **tylko system** | Ten sam fingerprint wykryty ponownie |

Każde inne przejście, w tym ręczne ustawienie `resolved`, to naruszona reguła (422).

### Pozostałe reguły
- **Wygasanie ryzyka, leniwie, bez schedulera:** `accepted_risk` z datą w przeszłości jest traktowane jak `open` przy ocenie bramki i przy następnym skanie (wtedy zapisywane jako `open`).
- **Deduplikacja:** ten sam fingerprint w kolejnym skanie nie tworzy nowego znaleziska, tylko aktualizuje `last_seen` (bez podbijania wersji).
- **Wersja** rośnie o 1 przy każdej zapisanej zmianie statusu (ręcznej i systemowej).
- **Kolejność błędów triage:** 400 (złe dane) → 409 (nieaktualna wersja) → 422 (reguła).
- **Spóźniony skan:** skan starszy niż ostatnio zastosowany dla repozytorium jest zapisywany jako przetworzony, ale nie zmienia znalezisk (`superseded`).
- Wszystkie reguły są metodami agregatu `Finding` (`Acknowledge`, `AcceptRisk`, `RevokeAcceptance`, `MarkSeen`, `MarkResolved`, `Triage`, `CheckVersion`, `EffectiveStatus`) i funkcją `Reconcile` w `internal/findings/domain`.

## Przepływ
1. **Logowanie**: `POST /auth/login` → `auth` → JWT (HS256, 10 min) z id użytkownika i jego uprawnieniami. **Tylko `gateway`** weryfikuje token (lokalnie, wspólnym sekretem, bez wywoływania `auth`), usuwa nagłówki `X-User-*` przysłane przez klienta i przekazuje modułom własne `X-User-Id` i `X-User-Permissions`. Moduły są dostępne tylko z sieci Dockera.
2. **Skan**: `POST /scans` + `Idempotency-Key` → `scanning`: sprawdza `idempotency_keys` (ta sama treść = zapisana odpowiedź, inna treść = 409), parsuje (400 przy błędzie), uruchamia reguły, odrzuca skan, którego zdarzenie przekroczyłoby 32 MiB (400), **w jednej transakcji** zapisuje `scans`, `violations`, klucz i wiersz `outbox` (`ScanCompleted`), zwraca 201 ze `scanId`.
3. **Relay**: worker czyta `outbox` i wysyła `POST findings/internal/events` (co najmniej raz, z ponowieniami).
4. **Przyjęcie w `findings`**, w jednej transakcji:
   0. Blokada repozytorium (`pg_advisory_xact_lock`) i znaleziska repozytorium `FOR UPDATE`.
   1. Znany `eventId` w `processed_events` → nic nie robi (`duplicate`). Skan starszy niż w `repo_scan_state` → nic nie zmienia (`superseded`).
   2. Dla każdego naruszenia: nowy fingerprint tworzy `Finding` (`open`, `version = 1`); znany aktualizuje `last_seen`; `resolved` wraca do `open`.
   3. Znaleziska repozytorium nieobecne w skanie → `resolved`.
   4. Przeterminowane `accepted_risk` → `open`.
   5. Zapisuje `eventId` w `processed_events` i ostatni przetworzony `scanId` repozytorium w `repo_scan_state`.
5. **Triage**: `PATCH /findings/{id}/status` + `If-Match: <wersja>`:
   - brak uzasadnienia lub daty → **400** (złe dane),
   - niedozwolone przejście albo CRITICAL bez roli zatwierdzającego → **422** (naruszona reguła),
   - nieaktualna wersja → **409** (konflikt stanu),
   - sukces podbija wersję.
6. **Bramka**: `GET /gates/{scanId}` → `policy` pyta `findings` (`GET /internal/scans/{scanId}/summary`) o stan repozytorium:
   - `findings` nie przetworzyło jeszcze tego `scanId` → **PENDING** (klient ponawia; nieznany `scanId` też, bo zdarzenie może być w drodze),
   - inaczej porównuje nierozwiązane znaleziska (`open` + `acknowledged`, wygasłe ryzyko liczone jako `open`) z progami `GATE_MAX_CRITICAL` / `GATE_MAX_HIGH` (domyślnie 0) → **PASS** albo **FAIL** z powodem dla każdego przekroczonego progu,
   - skan zastąpiony nowszym (`superseded`): **FAIL** z prośbą o nowy skan i `superseded_by` (stan repozytorium pochodzi z cudzego skanu),
   - `findings` nie odpowiada → **503** (nigdy zgadnięty werdykt).
7. **MCP**: serwer w `findings` (oficjalne `modelcontextprotocol/go-sdk`, Streamable HTTP bezstanowy, `POST /findings/mcp` przez gateway z tym samym JWT) z narzędziami `list_findings`, `get_finding`, `triage_finding` wywołuje te same przypadki użycia co REST (adapter `mcpapi`). Błąd przypadku użycia = błąd narzędzia z prefiksem rodzaju (`conflict:`, `rule violation:`...).

```
Analityk/CI --REST--> gateway --> auth
Agent AI ----MCP---->    |
                         +--> scanning --outbox--REST--> findings  (REST + MCP)
                         |                                  |
                         +--> policy <------REST (odczyt)---+
```

## Uprawnienia (`auth`)
Użytkownik dostaje uprawnienia tylko przez role. Kod sprawdza **uprawnienie**, nigdy nazwę roli.

| Rola | Uprawnienia |
|---|---|
| `admin` | `iam:manage` (tylko zarządzanie dostępem) |
| `viewer` (domyślna po rejestracji, od sesji 4) | `scans:read`, `findings:read`, `gates:read` |
| `analyst` (nadaje administrator) | `scans:create`, `scans:read`, `findings:read`, `findings:triage`, `gates:read` |
| `approver` | `scans:read`, `findings:read`, `findings:triage`, `findings:accept-critical`, `gates:read` |
| `ci` | `scans:create`, `scans:read`, `gates:read` |

Reguły: zawsze zostaje co najmniej jeden użytkownik z `iam:manage` (422; zmiany pod blokadą `pg_advisory_xact_lock`, test współbieżny), roli `viewer` nie da się usunąć (422), nieznany login i złe hasło dają ten sam komunikat. Zmiana ról działa od następnego logowania (uprawnienia są w tokenie).

## Dane
| Moduł | Tabele |
|---|---|
| `auth` | `users`, `roles`, `permissions`, `role_permissions`, `user_roles`, `schema_migrations` |
| `scanning` | `scans`, `violations`, `idempotency_keys`, `outbox` |
| `findings` | `findings`, `processed_events`, `repo_scan_state` |
| `policy` | brak (polityka w konfiguracji) |

## Mapowanie na wymagania 4.0
| Wymaganie | Realizacja |
|---|---|
| 3+ moduły | ✅ `scanning`, `findings`, `policy` (+ `auth`, `gateway`) |
| 2 protokoły, w tym MCP | ✅ REST + MCP (`findings/mcpapi`, testy prawdziwym klientem SDK, też przez gateway) |
| Architektura wnętrza | Porty i adaptery w `findings` (domena bez `pgx`/`chi`). Prostszy potok w `scanning`. Bezstanowe `policy` bez bazy (uzasadnienie w ADR) |
| Równoległe zmiany | ✅ `version` + `If-Match`, test 50 równoległych PATCH: 1 × 200, 49 × 409 |
| Zdarzenia nie giną | Outbox w transakcji w `scanning` |
| Powtórzone żądanie | `idempotency_keys` (`scanning`) + `processed_events` (`findings`) |
| Rodzaje błędów | 400 złe dane, 422 naruszona reguła, 409 konflikt stanu (+ 401, 403, 404); mapowanie w jednym miejscu: `platform/apperr` + `platform/httpjson`. Działa w `auth` |
| Kontrakt modułu | ✅ OpenAPI w `api/<moduł>.yaml`; każda odpowiedź w testach integracyjnych walidowana z kontraktem (`apitest.UseContract`), test zgodności tras routera z kontraktem |
| Testy integracyjne | ✅ testcontainers-go, prawdziwy Postgres, każdy przypadek użycia przez kontrakt |
| Testy architektoniczne | ✅ `depguard` w golangci-lint (`make lint`, pre-commit, CI): domena bez HTTP/bazy, `app` bez adapterów, moduły się nie importują |
| Ciągłość pracy z AI | ✅ `CLAUDE.md` (konwencje, wczytywany automatycznie) importuje `docs/STATUS.md` (stan prac, aktualizowany po każdej sesji) |

## Kandydaci na ADR
1. Outbox zamiast bezpośredniego wywołania REST między `scanning` a `findings`.
2. Optimistic zamiast pessimistic locking.
3. (opcjonalnie) Architektura dobrana do modułu: porty i adaptery w `findings`, potok w `scanning`, bezstanowe `policy`.

## Stos
Go, chi, pgx, Postgres, golang-jwt, bcrypt, testcontainers-go, oficjalne Go SDK MCP, docker compose.

Jakość i automatyzacja: `make` (start, testy, lint), golangci-lint (gofumpt, goimports, lintery), Prettier, `.editorconfig`, pre-commit, GitHub Actions (`ci-projekt.yml`: lint, unit, integration, build, e2e), kin-openapi (walidacja kontraktów w testach).

## Kolejne kroki
- [ ] Repozytorium w organizacji prowadzącego (ankieta o dostęp na Delcie).
- [x] Szkielet: struktura `cmd/` + `internal/` + `test/`, README, `make up`, `CLAUDE.md`, `docs/STATUS.md`.
- [x] `auth`: rejestracja, logowanie, RBAC, zarządzanie rolami + testy unit i integracyjne.
- [x] `gateway`: weryfikacja JWT, tożsamość w nagłówkach, test end-to-end.
- [x] Narzędzia: golangci-lint, Prettier, pre-commit, Makefile, GitHub Actions.
- [x] ADR i sprawozdanie (`docs/adr/`, `docs/SPRAWOZDANIE.md`).
- [x] `findings`: domena (tabela przejść, reconcile), REST, przyjęcie zdarzeń, testy unit i integracyjne, test 50 PATCH.
- [x] Testy architektoniczne (`depguard`).
- [x] `scanning` (parser, reguły, REST, outbox, testy).
- [x] `policy`: bramka PASS/FAIL/PENDING, endpoint podsumowania skanu w `findings`, testy, scenariusz CI w GitHub Actions.
- [x] Outbox, idempotentność skanów.
- [x] MCP w `findings` (narzędzia na tych samych przypadkach użycia).
- [x] Kontrakty OpenAPI dla modułów, sprawdzane testami.
- [x] Przegląd całości (`/code-review`) i poprawki (sesja 4).
- [x] Katalog 20 reguł skanowania (sesja 4).
- [x] ADR-y (sesja 5).
- [x] Sprawozdanie (do 5 stron + diagramy, sesja 5).

## Dziennik prac
- **2026-12-20** (gałąź `Docs`, sesja 5): ADR 0001 (outbox) i 0002 (optimistic locking) w `docs/adr/`; `docs/SPRAWOZDANIE.md` z mapą wymagań, regułami (kod + test), wynikiem pytania badawczego (1 × 200, 49 × 409 w 40 uruchomieniach z `-race`), zmianami względem zgłoszenia i diagramami C4 w Mermaid; README: demo w 5 poleceniach (`create-user.sh` + `ci-gate.sh`) i linki do dokumentów.
- **2026-12-20** (gałąź `Rules`, sesja 4; plan zakładał samą dokumentację): przegląd kodu (`/code-review high`) ostatniego PR i sesji 1–2. Poprawki: `ci-gate.sh` ponawia 502/503/504 i pomija `.terraform/`; treść ponad 1 MiB = 400 z jasnym komunikatem; rejestracja daje rolę `viewer` (wcześniej `analyst`: każdy mógł zeskanować puste repozytorium i „rozwiązać” cudze znaleziska), prawo do skanu nadaje administrator (`scripts/create-user.sh`, używany w CI i demo); zdarzenia do findings do 32 MiB, scanning odrzuca skan, którego zdarzenie by się nie zmieściło (wcześniej relay odrzucał je na stałe); triage nie cofa `last_seen` (`GREATEST`, test na store odtworzył wyścig); skrót bcrypt dla nieznanego loginu liczony przy starcie; gateway tylko na `127.0.0.1`. Katalog 20 reguł zamiast 4 (pliki według obszaru AWS, każda reguła z testem + i −, `examples/catalog`). Bruno: 57 żądań, 77 testów. Dokumentacja przeszła do sesji 5.
- **2026-12-20** (gałąź `PolicyAndMCP`, sesja 3 planu): `findings` dostaje `GET /internal/scans/{id}/summary` (czy skan przetworzony, czy zastąpiony, liczby znalezisk wg statusu i severity; spójność bez transakcji dzięki kolejności odczytów). Moduł `policy` (bez bazy): `Thresholds.Evaluate` w domenie, port `Findings` + adapter REST (503, gdy findings nie odpowiada), `GET /gates/{scanId}` przez gateway, uprawnienie `gates:read`. Decyzje: `acknowledged` blokuje bramkę, progi 0/0, skan zastąpiony = FAIL „scan again” (najpierw PASS według stanu po nowszym; zmienione po przeglądzie kodu, bo przepuszczało commit na podstawie cudzego skanu). MCP w `findings` (`mcpapi`, oficjalne Go SDK, bezstanowy Streamable HTTP pod `/findings/mcp`, tylko POST). Kontrakty OpenAPI (`api/*.yaml`) walidowane przy każdej odpowiedzi w testach integracyjnych + test zgodności tras (złapał `/findings/mcp` wystawione dla wszystkich metod). `scripts/ci-gate.sh` + `examples/` + zadanie `e2e` w GitHub Actions (skan → FAIL, poprawka → PASS). Bruno: foldery Gates i MCP (56 żądań, 76 testów). Przegląd kodu (`/code-review high`): 6 znalezisk, wszystkie poprawione (klucz idempotencji z commitem i uruchomieniem, kod 2 dla błędów skryptu, duże repozytoria przez stdin, ponowienia w e2e, GET/DELETE `/findings/mcp` = 405, zastąpiony skan = FAIL).
- **2026-12-20** (gałąź `Improvements`): porządki po przeglądzie: wspólne `platform/postgres.DB` (transakcje, migracje) dla store'ów auth, findings i scanning; wspólny klient testów `test/integration/apitest`; relay outboxa rezerwuje zdarzenia z dzierżawą 5 min i wysyła poza transakcją (test: relay padnięty w trakcie wysyłki, zdarzenie dochodzi po dzierżawie). Decyzja: `Severity` celowo osobno w scanning i findings.
- **2026-12-20** (gałąź `Scan-Module`): moduł `scanning` (sesja 2 planu): model zasobu z wartościami znanymi i nieznanymi, parser Terraform (HCL), 4 reguły (także osobne zasoby providera v4+), `POST /scans` z `Idempotency-Key` (powtórka = pierwszy skan, inna treść = 409), `GET /scans/{id}`, transakcyjny outbox i relay (co najmniej raz, ponowienia, odrzucenie przy 400, `SKIP LOCKED`). Gateway wystawia `/scans`. Testy: unit dla każdej reguły (+/−), parsera, skanu, idempotentności i relaya; integracyjne dla każdego przypadku użycia, awarii findings i dwóch relayów; end-to-end przez gateway. Testy integracyjne znalazły błąd: `next_attempt_at` z zegara bazy zamiast serwisu. Bruno: folder Scans, findings zasilane prawdziwymi skanami.
- **2026-12-16** (gałąź `findings`): moduł `findings` (sesja 1 planu): agregat `Finding` z regułami przejść, akceptacją ryzyka, wygasaniem i wersją, `Reconcile` w domenie, `POST /internal/events` (idempotentne przez `processed_events`, odporne na spóźnione skany przez `repo_scan_state`), `GET /findings`, `GET /findings/{id}`, `PATCH /findings/{id}/status` z `If-Match`. Gateway wystawia `/findings`, `/internal` nie. Testy: unit dla każdej reguły (+/-), integracyjne dla każdego przypadku użycia, end-to-end przez gateway, pytanie badawcze (1 × 200, 49 × 409). `depguard` jako testy architektoniczne, zadanie `build` w CI.
- **2026-12-15** (gałąź `Gateway-Auth`): szkielet, `auth` (rejestracja, logowanie, RBAC, API ról), `gateway` (JWT), wspólne pakiety `platform`, testy unit i integracyjne (z end-to-end), golangci-lint + Prettier + pre-commit, Makefile, GitHub Actions, `CLAUDE.md` + `docs/STATUS.md`. Zmiany względem pierwotnego planu: rejestracja i zarządzanie rolami zamiast samego seeda, pełny RBAC zamiast roli w tabeli `users`, JWT weryfikuje tylko gateway, MCP idzie przez gateway.

## Future work: integracja z CI (GitHub Actions)
Częściowo zrobione w sesji 3: `scripts/ci-gate.sh` (skan wszystkich `.tf`, odpytywanie bramki, kod wyjścia 0/1/2) i zadanie `e2e` w `ci-projekt.yml`, które stawia cały stack przez `docker compose`. Reszta poza zakresem oceny, do zrobienia, jeśli zostanie czas. Zmiana pliku `.tf` w PR uruchamia skan automatycznie, a wynik bramki blokuje merge.

- **Workflow** `on: pull_request` z `paths: ["**/*.tf"]` jako wyzwalacz. Skan zawsze obejmuje **wszystkie** pliki `.tf` w repozytorium (`find`), nie tylko zmienione, bo na tym opiera się automatyczne `resolved`.
- **Klient CLI `cmd/scanctl`** (rekomendowany): znajduje pliki, buduje payload, wysyła `POST /scans` z `Idempotency-Key` = SHA commita, odpytuje `GET /gates/{scanId}` dopóki jest `PENDING` (z limitem czasu) i kończy z kodem 0 (PASS) albo 1 (FAIL).
- **Composite action** opakowująca `scanctl`, żeby inne repozytoria dodawały jedną linijkę `uses:`.
- **Token** JWT z rolą `ci` w sekretach repozytorium.
- **Opcjonalnie:** komentarz do PR z listą znalezisk (`gh pr comment`).
- **Dostępność:** runner musi dosięgnąć skanera: hosting w chmurze, tunel albo cały stack w jobie przez `docker compose up` (bez hostingu, pasuje do wymagania „jedno polecenie”).
- **Nie robić:** GitHub App ani webhooków nasłuchujących pushy, bo to osobny duży kawałek poza sednem projektu.
