# Skaner bezpieczeństwa IaC: podsumowanie projektu

Cel: ocena **4.0**. Język: **Go**. Wymagania: `WYMAGANIA.md`.

## Idea
Aplikacja przyjmuje pliki Infrastructure as Code (na start Terraform `.tf`), sprawdza je prostymi regułami bezpieczeństwa i zarządza wynikami: deduplikacja, triage (zmiana statusu), bramka jakości dla CI. Sednem projektu jest zarządzanie znaleziskami, a nie parsowanie, więc skaner jest świadomie prosty.

Rozszerzalność (OCP): nowy format IaC, np. Kubernetes YAML, to nowa implementacja portu `Parser`, bez zmian w regułach ani w reszcie systemu.

## Moduły
| Moduł | Rola | Złożoność |
|---|---|---|
| `gateway` | Wejście REST: reverse proxy (`httputil.ReverseProxy`), weryfikacja JWT | Prosta (infrastruktura) |
| `auth` | Użytkownicy wpisani przy starcie (seed, bez rejestracji), role (analityk, zatwierdzający, ci), `POST /auth/login` → JWT | Uproszczona |
| `scanning` | Przyjmuje skan, parsuje, uruchamia reguły, publikuje `ScanCompleted` | Średnia |
| `findings` (**rdzeń**) | Cykl życia znaleziska, deduplikacja, triage, serwer MCP | Pełna domena |
| `policy` | Bramka jakości, werdykt PASS/FAIL/PENDING. **Bezstanowa**: polityka w konfiguracji, bez bazy | Prosta |

Każdy moduł ma osobny folder, własny model i kontrakt. Jeden Postgres, osobny schemat dla modułów ze stanem (`auth`, `scanning`, `findings`), brak odczytów między schematami.

### Struktura repozytorium
Jeden moduł Go, jeden `docker-compose.yml` (jedno polecenie uruchomienia):
```
cmd/<usługa>/main.go        # gateway, auth, scanning, findings, policy
internal/<moduł>/...        # model, przypadki użycia, adaptery
internal/platform/...       # wspólne: middleware JWT, mapowanie błędów na HTTP (DRY)
```

## Skanowanie
```
plik .tf -> Parser -> []Resource -> Rule.Check(resource) -> []Violation -> Finding
```
- `Resource{Address, Type, File, Attributes}`: wspólny model niezależny od formatu.
- `Parser` (port): `Supports`, `Parse`. Terraform przez `hashicorp/hcl/v2`.
- `Rule` (interfejs): `ID`, `Severity`, `Check`. Start od 4-5 reguł Terraform:
  - `aws_s3_bucket` z `acl = "public-read"`,
  - `aws_security_group` z `cidr_blocks = ["0.0.0.0/0"]`,
  - `aws_db_instance` z `publicly_accessible = true`,
  - `aws_ebs_volume` bez `encrypted = true`.
- Każda reguła ma test pozytywny i negatywny (wymaganie 3.0).
- `fingerprint = hash(ruleID + file + resource.Address)`. Zmiana nazwy pliku daje nowe znalezisko (świadome uproszczenie).
- **Założenie: skan zawsze obejmuje całe repozytorium.** Na tym opiera się automatyczne `resolved`.
- Poza zakresem: zmienne, moduły Terraform, `terraform plan`, wywoływanie Trivy/Checkova.

## Pojęcia
- **Violation**: jednorazowy wynik jednego skanu.
- **Finding**: trwały obiekt między skanami (status, wersja, first/last seen), któremu zmienia się status.
- **Policy**: progi decydujące, czy skan przechodzi (np. 0 otwartych CRITICAL, max 5 HIGH, zaakceptowane ryzyko się nie liczy).

## Reguły domenowe (`findings`)

### Przejścia stanów
| Z | Do | Kto | Warunek |
|---|---|---|---|
| `open` | `acknowledged` | analityk | — |
| `open`, `acknowledged` | `accepted_risk` | analityk / zatwierdzający | Uzasadnienie i data wygaśnięcia w przyszłości. **CRITICAL tylko rola zatwierdzającego** |
| `accepted_risk` | `open` | analityk / zatwierdzający | Ręczne odwołanie akceptacji |
| `open`, `acknowledged`, `accepted_risk` | `resolved` | **tylko system** | Znaleziska nie ma w kolejnym (pełnym) skanie repozytorium |
| `resolved` | `open` | **tylko system** | Ten sam fingerprint wykryty ponownie |

Każde inne przejście, w tym ręczne ustawienie `resolved`, to naruszona reguła (422).

### Pozostałe reguły
- **Wygasanie ryzyka, leniwie, bez schedulera:** `accepted_risk` z datą w przeszłości jest traktowane jak `open` przy ocenie bramki i przy następnym skanie (wtedy zapisywane jako `open`).
- **Deduplikacja:** ten sam fingerprint w kolejnym skanie nie tworzy nowego znaleziska, tylko aktualizuje `last_seen`.

## Przepływ
1. **Logowanie**: `POST /auth/login` → `auth` → JWT z rolą. `gateway` i usługi weryfikują token lokalnie wspólnym sekretem (HS256), bez wywoływania `auth` przy każdym żądaniu.
2. **Skan**: `POST /scans` + `Idempotency-Key` → `scanning`: sprawdza `idempotency_keys` (ta sama treść = zapisana odpowiedź, inna treść = 409), parsuje (400 przy błędzie), uruchamia reguły, **w jednej transakcji** zapisuje `scans`, `violations`, klucz i wiersz `outbox` (`ScanCompleted`), zwraca 201 ze `scanId`.
3. **Relay**: worker czyta `outbox` i wysyła `POST findings/internal/events` (co najmniej raz, z ponowieniami).
4. **Przyjęcie w `findings`**, w jednej transakcji:
   1. Znany `eventId` w `processed_events` → nic nie robi.
   2. Dla każdego naruszenia: nowy fingerprint tworzy `Finding` (`open`, `version = 1`); znany aktualizuje `last_seen`; `resolved` wraca do `open`.
   3. Znaleziska repozytorium nieobecne w skanie → `resolved`.
   4. Przeterminowane `accepted_risk` → `open`.
   5. Zapisuje `eventId` w `processed_events` i ostatni przetworzony `scanId` repozytorium w `repo_scan_state`.
5. **Triage**: `PATCH /findings/{id}/status` + `If-Match: <wersja>`:
   - brak uzasadnienia lub daty → **400** (złe dane),
   - niedozwolone przejście albo CRITICAL bez roli zatwierdzającego → **422** (naruszona reguła),
   - nieaktualna wersja → **409** (konflikt stanu),
   - sukces podbija wersję.
6. **Bramka**: `GET /gates/{scanId}` → `policy` pyta `findings` (REST) o stan repozytorium:
   - `findings` nie przetworzyło jeszcze tego `scanId` → **PENDING** (klient ponawia),
   - inaczej porównuje otwarte znaleziska (z wygasłym ryzykiem liczonym jako otwarte) z polityką z konfiguracji → **PASS** albo **FAIL** z powodami.
7. **MCP**: serwer w `findings` (oficjalne Go SDK MCP, transport HTTP, ten sam JWT) z narzędziami `list_findings`, `get_finding`, `triage_finding` wywołuje te same przypadki użycia co REST (inny adapter).

```
Analityk/CI --REST--> gateway --> auth
                         |
                         +--> scanning --outbox--REST--> findings <--MCP-- Agent AI
                         |                                  |
                         +--> policy <------REST (odczyt)---+
```

## Dane
| Moduł | Tabele |
|---|---|
| `auth` | `users` (z rolą) |
| `scanning` | `scans`, `violations`, `idempotency_keys`, `outbox` |
| `findings` | `findings`, `processed_events`, `repo_scan_state` |
| `policy` | brak (polityka w konfiguracji) |

## Mapowanie na wymagania 4.0
| Wymaganie | Realizacja |
|---|---|
| 3+ moduły | `scanning`, `findings`, `policy` (+ `auth`, `gateway`) |
| 2 protokoły, w tym MCP | REST + MCP |
| Architektura wnętrza | Porty i adaptery w `findings` (domena bez `pgx`/`chi`). Prostszy potok w `scanning`. Bezstanowe `policy` bez bazy (uzasadnienie w ADR) |
| Równoległe zmiany | `version` + `If-Match`, test z równoległymi PATCH |
| Zdarzenia nie giną | Outbox w transakcji w `scanning` |
| Powtórzone żądanie | `idempotency_keys` (`scanning`) + `processed_events` (`findings`) |
| Rodzaje błędów | 400 złe dane, 422 naruszona reguła, 409 konflikt stanu |
| Testy integracyjne | testcontainers-go, prawdziwy Postgres, przez kontrakt |
| Testy architektoniczne | go-arch-lint albo własne testy importów |
| Ciągłość pracy z AI | `CLAUDE.md` (wczytywany automatycznie) + `docs/STATUS.md` aktualizowany po każdej sesji |

## Kandydaci na ADR
1. Outbox zamiast bezpośredniego wywołania REST między `scanning` a `findings`.
2. Optimistic zamiast pessimistic locking.
3. (opcjonalnie) Architektura dobrana do modułu: porty i adaptery w `findings`, potok w `scanning`, bezstanowe `policy`.

## Stos
Go, chi, pgx, Postgres, testcontainers-go, oficjalne Go SDK MCP, docker compose (jedno polecenie uruchomienia).

## Kolejne kroki
- [ ] Repozytorium w organizacji prowadzącego (ankieta o dostęp na Delcie).
- [ ] Szkielet: struktura `cmd/` + `internal/`, README z jednym poleceniem, `CLAUDE.md`, `docs/STATUS.md`, szablony ADR i sprawozdania.
- [ ] `findings`: domena (tabela przejść) + testy jednostkowe.
- [ ] `scanning`, potem `policy`, `auth`, `gateway`.
- [ ] MCP, outbox, idempotentność, testy współbieżności i architektury.
- [ ] Sprawozdanie (do 5 stron + diagramy).

## Future work: integracja z CI (GitHub Actions)
Poza zakresem oceny, do zrobienia, jeśli zostanie czas. Zmiana pliku `.tf` w PR uruchamia skan automatycznie, a wynik bramki blokuje merge.

- **Workflow** `on: pull_request` z `paths: ["**/*.tf"]` jako wyzwalacz. Skan zawsze obejmuje **wszystkie** pliki `.tf` w repozytorium (`find`), nie tylko zmienione, bo na tym opiera się automatyczne `resolved`.
- **Klient CLI `cmd/scanctl`** (rekomendowany): znajduje pliki, buduje payload, wysyła `POST /scans` z `Idempotency-Key` = SHA commita, odpytuje `GET /gates/{scanId}` dopóki jest `PENDING` (z limitem czasu) i kończy z kodem 0 (PASS) albo 1 (FAIL).
- **Composite action** opakowująca `scanctl`, żeby inne repozytoria dodawały jedną linijkę `uses:`.
- **Token** JWT z rolą `ci` w sekretach repozytorium.
- **Opcjonalnie:** komentarz do PR z listą znalezisk (`gh pr comment`).
- **Dostępność:** runner musi dosięgnąć skanera: hosting w chmurze, tunel albo cały stack w jobie przez `docker compose up` (bez hostingu, pasuje do wymagania „jedno polecenie”).
- **Nie robić:** GitHub App ani webhooków nasłuchujących pushy, bo to osobny duży kawałek poza sednem projektu.
