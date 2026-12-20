# Stan prac

Ostatnia aktualizacja: 2026-12-20, gałąź `Docs` (sesja 5 zamknięta, do PR).

## Zrobione

- [x] Szkielet: `cmd/`, `internal/`, `test/`, Dockerfile (jeden dla wszystkich usług), `docker-compose.yml`.
- [x] **auth**: rejestracja (rola `analyst`), logowanie (JWT HS256, 10 min), zarządzanie rolami
      i uprawnieniami (`iam:manage`), administrator tworzony przy pierwszym starcie z `ADMIN_LOGIN` / `ADMIN_PASSWORD`.
- [x] **gateway**: reverse proxy, weryfikacja JWT, nagłówki `X-User-*`, trasy domyślnie chronione.
- [x] **platform**: `apperr`, `httpjson`, `identity`, `token`, `postgres` (połączenie + migracje),
      `httpserver`, `config`.
- [x] Testy unit + integracyjne (w tym end-to-end gateway → auth → Postgres), przechodzą z `-race`.
- [x] `.editorconfig`, golangci-lint, Prettier, pre-commit, Makefile, GitHub Actions.
- [x] **findings** (sesja 1): agregat `Finding` z regułami przejść, akceptacją ryzyka (CRITICAL tylko z
      `findings:accept-critical`), leniwym wygasaniem ryzyka i wersją; `Reconcile` w domenie (nowe = `open`,
      brak w skanie = `resolved`, powrót = `open`, deduplikacja po fingerprincie); `POST /internal/events`
      (`processed_events`, `repo_scan_state`, blokada repozytorium), `GET /findings`, `GET /findings/{id}`,
      `PATCH /findings/{id}/status` z `If-Match` (400/409/422). Gateway wystawia `/findings`, nie `/internal`.
- [x] Pytanie badawcze: 50 równoległych PATCH z tą samą wersją daje **1 × 200 i 49 × 409**, w bazie wersja 2
      i jedna spójna zmiana (`TestFiftyConcurrentTriagesSaveExactlyOne`).
- [x] Testy architektoniczne: `depguard` w `.golangci.yml` (domena bez HTTP i bazy, `app` bez adapterów,
      moduły się nie importują, `platform` i `gateway` bez modułów). Sprawdzone celowym złym importem.
- [x] CI: nowe zadanie `build` (`docker compose build`).
- [x] **scanning** (sesja 2): model `Resource` / `Body` / `Value` (wartość znana albo `Unknown`), port `Parser` + adapter Terraform (`hashicorp/hcl/v2`), interfejs `Rule` + 4 reguły (`S3_PUBLIC_ACL` CRITICAL,
      `SG_OPEN_TO_WORLD` HIGH, `RDS_PUBLICLY_ACCESSIBLE` HIGH, `EBS_UNENCRYPTED` MEDIUM), `Scan` z naruszeniami
      w stałej kolejności; `POST /scans` z `Idempotency-Key` (ta sama treść = pierwszy skan, inna = 409),
      `GET /scans/{id}`; skan, naruszenia, klucz i zdarzenie w jednej transakcji; relay outboxa w procesie
      scanning (co najmniej raz, ponowienia 1 s → 1 min, 400 = odrzucone na stałe, rezerwacja zdarzeń z dzierżawą 5 min).
- [x] Testy scanning: unit (każda reguła + i −, parser, skan, idempotentność, relay), integracyjne (każdy
      przypadek użycia, 20 równoległych powtórek = 1 skan, zdarzenie czeka przy awarii findings i dochodzi
      później, dwa relaye nie wysyłają tego samego), end-to-end przez gateway: skan → znaleziska.
- [x] Porządki (gałąź `Improvements`): wspólne `platform/postgres.DB` z `InTx` zamiast 3 kopii w store'ach,
      wspólny klient testów kontraktu `test/integration/apitest` zamiast 4 kopii (te same 65 testów),
      relay z dzierżawą zamiast transakcji trwającej przez wysyłkę HTTP (test padniętego relaya).
- [x] Bruno: folder `3 Scans`, findings dostaje skany przez `POST /scans`; `make findings-port` usunięty.
      Cała kolekcja przechodzi w CLI (41 żądań, 55 testów).
- [x] **policy** (sesja 3): bramka bez bazy, `GET /gates/{scanId}` (`gates:read`) → `PASS` / `FAIL` z powodami /
      `PENDING`; progi `GATE_MAX_CRITICAL` / `GATE_MAX_HIGH` (domyślnie 0); nierozwiązane = `open` + `acknowledged`;
      port `Findings` + adapter REST, 503 gdy findings nie odpowiada. Findings: `GET /internal/scans/{id}/summary`.
      Gateway wystawia `/gates`, nowa reguła `depguard`, usługa w docker-compose. Nowy rodzaj błędu `apperr.Unavailable` (503).
- [x] **MCP** w findings (`internal/findings/mcpapi`): oficjalne Go SDK, bezstanowy Streamable HTTP pod `POST /findings/mcp`
      (przez gateway, JWT), narzędzia `list_findings`, `get_finding`, `triage_finding` na tych samych metodach
      `app.Service` co REST; błędy jako błędy narzędzi z prefiksem rodzaju (`conflict:`, `rule violation:`...).
- [x] **Kontrakty OpenAPI** (`api/*.yaml`) dla auth, scanning, findings, policy; każda odpowiedź w testach integracyjnych
      walidowana z kontraktem (`apitest.UseContract`, kin-openapi), `test/unit/contract` porównuje kontrakt z trasami routerów.
- [x] Testy: unit dla każdego werdyktu i granic progów; integracyjne policy na prawdziwym findings (także findings
      wyłączone); MCP prawdziwym klientem SDK (`test/integration/mcptest`), też przez gateway; end-to-end scenariusz CI
      przez gateway: skan → PENDING → FAIL → poprawka → PASS.
- [x] CI: zadanie `e2e` (system w Dockerze, `scripts/ci-gate.sh` na `examples/insecure` → FAIL i `examples/secure` → PASS),
      działa na GitHubie (od sesji 4 użytkownik z rolą `ci` przez `scripts/create-user.sh`).
- [x] Bruno: foldery `6 Gates` i `7 MCP`, cała kolekcja przechodzi w CLI (56 żądań, 76 testów).
- [x] Przegląd (`/code-review`) ostatniego PR: `ci-gate.sh` ponawia 502/503/504 i pomija `.terraform/`,
      treść ponad 1 MiB daje 400 z jasnym komunikatem.
- [x] **Katalog 20 reguł** (gałąź `Rules`): reguły podzielone na pliki według obszaru (`domain/rules_<obszar>.go`:
      storage, network, database, compute, access, audit), 16 nowych reguł, każda z testem + i −;
      [examples/catalog](../examples/catalog/main.tf) łamie każdą regułę raz (test integracyjny przez parser i HTTP);
      `rule_id` w `api/scanning.yaml` z pełną listą.
- [x] Przegląd sesji 1–2 i poprawki: rejestracja daje rolę `viewer` (tylko odczyt), prawo do skanu nadaje
      administrator (`scripts/create-user.sh`, CI i Bruno też); zdarzenia do findings do 32 MiB, a scanning odrzuca skan,
      którego zdarzenie by się nie zmieściło (400, nic nie zapisane); triage nie cofa `last_seen` (test na store);
      skrót bcrypt dla nieznanego loginu liczony przy starcie; gateway nasłuchuje tylko na `127.0.0.1`.
      Bruno: 57 żądań, 77 testów.
- [x] **Dokumentacja** (sesja 5): [ADR 0001](adr/0001-outbox-zamiast-bezposredniego-rest.md),
      [ADR 0002](adr/0002-optimistic-zamiast-pessimistic-locking.md), [sprawozdanie](SPRAWOZDANIE.md) z diagramami C4,
      demo w README; test pytania badawczego powtórzony 40 razy: zawsze 1 × 200, 49 × 409.
- [x] `make e2e` ([scripts/e2e.sh](../scripts/e2e.sh)): cały system w kontenerach na pustej bazie (osobny projekt
      compose, port 18080), bramka FAIL / PASS, kolekcja Bruno; `make check` = lint + test + e2e.
- [x] Kontener z narzędziami ([scripts/toolbox.sh](../scripts/toolbox.sh), [toolbox.Dockerfile](../scripts/toolbox.Dockerfile)):
      Go, golangci-lint v2.16.0, make, curl, jq, klient Dockera z Compose. Przez niego idą cele Makefile i hooki
      pre-commit z Go, więc na komputerze wystarczy Docker; `LOCAL=1` = narzędzia lokalne (tak działa CI).
      Bez sieci hosta (testcontainers przez `host.docker.internal`, e2e w sieci compose), więc działa też
      na macOS i Windows (WSL2); sprawdzone na Linuxie.

## Decyzje (materiał do sprawozdania)

| Decyzja                                                                                            | Dlaczego                                                                                                                |
| -------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| JWT bez Redisa, ważny 10 min                                                                       | weryfikacja bez pytania auth i bez dodatkowej usługi; cena: zmiana ról działa od następnego logowania                   |
| JWT weryfikuje tylko gateway, moduły czytają `X-User-*`                                            | weryfikacja w jednym miejscu; moduły dostępne tylko z sieci Dockera                                                     |
| RBAC: users, roles, permissions, role_permissions, user_roles                                      | uprawnienia tylko przez role, kod sprawdza uprawnienie, nie rolę                                                        |
| Role: `admin` (tylko `iam:manage`), `analyst`, `approver` (`findings:accept-critical`), `ci`       | najmniejsze uprawnienia; „CRITICAL akceptuje tylko approver” sprawdzane przez uprawnienie                               |
| Zawsze zostaje ≥1 użytkownik z `iam:manage` (422)                                                  | inaczej nikt nie mógłby już zmienić ról; zmiany IAM pod blokadą `pg_advisory_xact_lock`, test współbieżny               |
| Roli `analyst` nie da się usunąć (422)                                                             | dostaje ją każdy nowy użytkownik                                                                                        |
| Własny prosty mechanizm migracji zamiast biblioteki                                                | ok. 50 linii, każdy plik w transakcji i tylko raz                                                                       |
| Kolejność błędów triage: 400 → 409 → 422                                                           | najpierw złe dane, potem nieaktualna wersja; reguł nie sprawdzamy na stanie, którego klient nie widział                 |
| Wersja rośnie tylko przy zmianie statusu, nie przy `last_seen`                                     | kolejny skan z tym samym problemem nie unieważnia wersji, którą analityk właśnie ogląda                                 |
| Wygasłe ryzyko: liczone jako `open` przy odczycie, zapisywane przy następnej zmianie lub skanie    | bez schedulera; reguła w jednym miejscu (`Finding.EffectiveStatus`), filtr `status` liczony w Go                        |
| Fingerprint liczy findings (`sha256(rule, file, resource)`), unikalny w repozytorium               | deduplikacja to odpowiedzialność findings; scanning wysyła tylko naruszenia                                             |
| Starszy skan dostarczony po nowszym nie zmienia znalezisk (`superseded`)                           | outbox z ponowieniami może zmienić kolejność; inaczej stary skan „naprawiałby” nowe problemy                            |
| Przyjęcie skanu pod `pg_advisory_xact_lock(repozytorium)` + `FOR UPDATE`                           | dwa skany tego samego repo nie tworzą duplikatów; triage w trakcie skanu dostaje 409                                    |
| `/internal/events` bez tożsamości, chronione tylko siecią Dockera                                  | gateway tego nie wystawia (test), moduły nie mają portów na zewnątrz                                                    |
| `depguard` jako testy architektoniczne                                                             | działa w istniejącym `make lint`, pre-commit i CI, bez osobnego frameworka                                              |
| Parser HCL bez kontekstu: `var`, odwołania i funkcje = `Unknown`, `null` = nie ustawione           | bez `terraform plan`; reguła nigdy nie zgłasza `Unknown`, więc brak fałszywych alarmów kosztem pominięć                 |
| Reguły S3 i SG sprawdzają też osobne zasoby (`aws_s3_bucket_acl`, `aws_security_group_rule`...)    | nowszy provider AWS (v4+) przenosi te ustawienia do osobnych zasobów                                                    |
| Plik bez parsera = 400 (nie pomijamy go)                                                           | pominięty plik ukryłby jego problemy, a findings uznałby je za naprawione                                               |
| Jedno naruszenie reguły na zasób (np. kilka otwartych `ingress`)                                   | fingerprint w findings to reguła + plik + zasób, więc i tak byłoby jedno znalezisko                                     |
| `Idempotency-Key` w obrębie użytkownika, hash treści niezależny od kolejności plików               | klucze różnych klientów się nie zderzają; ta sama treść w innej kolejności to ta sama prośba                            |
| Klucz zajmowany przed zapisem skanu, FK `DEFERRABLE INITIALLY DEFERRED`                            | równoległa powtórka czeka na unikalnym kluczu i dostaje pierwszy skan zamiast drugiego                                  |
| Relay jako gorutyna w scanning, nie osobna usługa                                                  | prościej; `FOR UPDATE SKIP LOCKED` pozwala uruchomić kilka instancji bez podwójnej wysyłki                              |
| Relay rezerwuje zdarzenia z dzierżawą (5 min) i wysyła poza transakcją                             | wolny findings nie trzyma połączeń i blokad; cena: zdarzenie padniętego relaya czeka do końca dzierżawy                 |
| `Severity` osobno w scanning i findings, bez wspólnego pakietu                                     | każdy moduł ma własny model; wspólny jest tylko kontrakt zdarzenia (tekst `"HIGH"`), nie typ w Go                       |
| Wspólne `platform/postgres.DB` (transakcje) i `test/integration/apitest` (klient testów)           | ten sam kod był w 3 store'ach i 4 pakietach testów (DRY); moduły dalej nie importują się nawzajem                       |
| Czasy outboxa z zegara serwisu, nie `now()` bazy                                                   | relay porównuje je z zegarem serwisu; przy rozjechanych zegarach zdarzenie czekało bez powodu (test)                    |
| Skan bez naruszeń też wysyła `ScanCompleted`                                                       | tylko tak findings rozwiązuje naprawione problemy                                                                       |
| Bramkę blokują `open` i `acknowledged`, nie `accepted_risk`                                        | `acknowledged` to tylko „widzę”; przepuszcza jawna akceptacja z powodem i terminem (CRITICAL: approver)                 |
| Progi bramki domyślnie 0 / 0, MEDIUM i LOW nie blokują                                             | każdy CRITICAL i HIGH trzeba naprawić albo jawnie zaakceptować; progi zmienia env bez zmiany kodu                       |
| Skan zastąpiony nowszym: zawsze `FAIL` „scan again” + `superseded_by` (zmiana po przeglądzie)      | stan repo pochodzi z cudzego skanu (inny commit lub gałąź), PASS byłby dziurą; ponowienie robi nowy skan                |
| Klucz idempotencji w `ci-gate.sh` z commita i uruchomienia pipeline'u (`GITHUB_RUN_ID`, próba)     | sam hash treści zwracał stary skan po powrocie do starego kodu; powtórka żądania dalej nie dubluje skanu                |
| Nieznany `scanId` w bramce to `PENDING`, nie 404                                                   | zdarzenie może jeszcze iść przez outbox; CI i tak ma limit czasu (`ci-gate.sh`, `GATE_TIMEOUT`)                         |
| Findings nie odpowiada → bramka 503                                                                | brak danych to nie `PASS`; szczegóły w logu, w odpowiedzi ogólny komunikat bez adresów wewnętrznych                     |
| Liczby statusów liczy findings, o blokowaniu decyduje policy                                       | reguła bramki w domenie policy (`ScanState.Unresolved`), findings nie zna pojęcia bramki                                |
| Podsumowanie skanu bez transakcji: najpierw znaleziska, potem stan repozytorium                    | skan zapisuje oba w jednej transakcji, więc `superseded: false` gwarantuje liczby z tego skanu                          |
| MCP jako drugi adapter w findings, nie osobna usługa                                               | te same przypadki użycia i reguły bez duplikacji; moduł ma dwa wejścia (REST, MCP)                                      |
| MCP bezstanowy, tylko POST, pod `/findings/mcp`                                                    | działa za gatewayem jak każda trasa, bez sesji; gateway nie wymaga zmian                                                |
| Kontrakt pisany ręcznie, pilnowany walidacją każdej odpowiedzi w testach                           | bez generatora; istniejące testy stają się testami kontraktu; schematy bez nieznanych pól łapią zmiany                  |
| Treść żądania do 1 MiB, ponad limit 400 z jasnym komunikatem (nie 413, bez wysyłki w częściach)    | wystarcza na repozytoria z projektu (YAGNI); bez nowego rodzaju błędu i zmian kontraktów                                |
| `ci-gate.sh` ponawia 502/503/504 jak `PENDING`, pomija `.terraform/`                               | chwilowa niedostępność modułu to nie błąd pipeline'u; pobrane moduły to cudzy kod (po przeglądzie)                      |
| 20 reguł, każda na jednym zasobie, pliki według obszaru AWS                                        | bez grafu zasobów parser zostaje prosty; plik na obszar zamiast jednego długiego `rules.go`                             |
| Brak atrybutu = naruszenie tylko, gdy AWS domyślnie wyłącza ochronę (szyfrowanie, rotacja, IMDSv2) | zgodnie z faktycznym zachowaniem AWS; reguła dalej nie zgłasza `Unknown`, więc bez fałszywych alarmów                   |
| Polityka IAM czytana tylko z tekstu JSON (też heredoc), `jsonencode` = `Unknown`                   | parser nie wylicza funkcji; lepiej pominąć niż zgadywać                                                                 |
| Rejestracja daje `viewer` (odczyt), skan i triage nadaje administrator                             | skan dowolnego repo rozwiązuje jego znaleziska; bez właścicieli repozytoriów (poza zakresem) to jedyna ochrona          |
| Zdarzenie do 32 MiB, scanning sprawdza rozmiar przed zapisem (400)                                 | przyjęty skan zawsze da się dostarczyć; bez „chudego” zdarzenia i dzielenia na części (prościej, ADR outboxa bez zmian) |
| `last_seen` nigdy się nie cofa (`GREATEST` w `UpdateFinding`)                                      | skan zmienia go bez podbicia wersji, więc triage wczytany przed skanem nadpisywał nowszy czas (po przeglądzie)          |

## Zmiany względem pierwotnego planu (naniesione w `ignore/PROJEKT.md` i `ignore/ZAKRES_PRAC.txt`)

- Auth ma rejestrację i API do zarządzania rolami (plan zakładał tylko seed).
- Pełny RBAC zamiast tabeli `users` z rolą.
- JWT weryfikuje tylko gateway (plan: gateway i moduły).
- MCP ma przechodzić przez gateway (plan: bezpośrednio do findings).
- Rejestracja daje rolę `viewer` (tylko odczyt), nie `analyst` (po przeglądzie, 2026-12-20).
- 20 reguł skanowania zamiast 4.
- `ignore/ZGLOSZENIE.txt` nie wspomina o administratorze i rejestracji (zgłoszenie już wysłane, nie zmieniamy).

## Plan na resztę projektu

5 sesji (sesja 4 dodana po przeglądzie). Kolejność wynika z zależności: scanning wysyła wyniki do findings, a policy pyta findings,
więc findings jest pierwsze. Po każdej sesji: `make lint && make test`, kilka małych commitów,
aktualizacja śladu prac (patrz CLAUDE.md).

Ustalenia wspólne dla wszystkich sesji:

- Endpointy między modułami mają prefiks `/internal/...` i **nie są wystawione w gatewayu**
  (dostępne tylko w sieci Dockera).
- Każdy nowy moduł: własny schemat w Postgresie (poza policy), trasy w gatewayu domyślnie chronione,
  dostęp sprawdzany uprawnieniem (`findings:read`, `scans:create`...).
- Wzór struktury jak w auth: `domain` / `app` / `postgres` / `httpapi` + testy w `test/unit` i `test/integration`.
- **Kolekcja Bruno (`bruno/`) rośnie razem z API:** każdy nowy endpoint dostaje żądanie z testami
  (sukces + typowe błędy) w folderze modułu, wpięte w scenariusz Runnera (zmienne `bru.setVar`).
  W sesji 2 skan idzie przez `POST /scans` w gatewayu, więc „Deliver scan” i `make findings-port` przestaną być potrzebne.

### Sesja 1: findings (rdzeń) — zamyka 3.0 i dużą część 4.0 ✅ (2026-12-16)

1. Domena: agregat `Finding` (status, severity, fingerprint, version, first/last seen, akceptacja ryzyka).
   Reguły jako metody: `Acknowledge`, `AcceptRisk(reason, until, by)`, `RevokeAcceptance`,
   `MarkResolved`, `Reopen`, wygasanie akceptacji. Tabela przejść, ręczne `resolved` = 422,
   CRITICAL tylko z `findings:accept-critical`.
2. Przyjęcie wyników skanu (`POST /internal/events`, zdarzenie `ScanCompleted`) w jednej transakcji:
   deduplikacja po fingerprincie, nowe = `open`, brak w skanie = `resolved`, powrót = `open`,
   wygasłe ryzyko = `open`, `processed_events` (duplikat zdarzenia nic nie robi), `repo_scan_state`.
3. REST przez gateway: `GET /findings` (filtry: repo, status, severity), `GET /findings/{id}`,
   `PATCH /findings/{id}/status` z `If-Match: <wersja>` (400 / 409 / 422).
4. Testy: unit dla każdej reguły (+ i -), integracyjne dla każdego przypadku użycia,
   **test 50 równoległych PATCH** (pytanie badawcze: oczekiwane 1 × 200 i 49 × 409).
5. Testy architektoniczne: `depguard` w `.golangci.yml` (domena bez pgx/chi/net/http, moduły się nie importują).

Gotowe, gdy: findings działa przez gateway, test 50 żądań przechodzi, `depguard` pilnuje granic.

### Sesja 2: scanning + outbox — zamyka komunikację między modułami i niezawodność ✅ (2026-12-20)

1. Model: `Resource`, `Violation`, `Scan`; port `Parser` (`Supports`, `Parse`) + parser Terraform
   (`hashicorp/hcl/v2`); interfejs `Rule` + 4 reguły (S3 public-read, SG 0.0.0.0/0,
   RDS publicly_accessible, EBS bez szyfrowania), każda z testem + i -.
2. `POST /scans` (pliki w treści żądania, wymagany `Idempotency-Key`: ten sam klucz i treść = ta sama
   odpowiedź, inna treść = 409; błąd parsowania = 400), `GET /scans/{id}`.
3. W jednej transakcji: skan, naruszenia, klucz idempotentności i wiersz `outbox`.
4. Relay: worker wysyła `outbox` do `findings /internal/events` z ponowieniami (co najmniej raz).
5. Testy: idempotentność, outbox przy wyłączonym findings (zdarzenie czeka i dochodzi później),
   end-to-end: skan → znaleziska.

Gotowe, gdy: wysłany skan tworzy znaleziska, a powtórka i awaria findings niczego nie psują.

### Sesja 3: policy + MCP — zamyka 4.0 w kodzie ✅ (2026-12-20)

1. policy (bez bazy): progi z konfiguracji (env), `GET /gates/{scanId}` → pyta findings
   (`GET /internal/...`: czy skan przetworzony, liczby otwartych CRITICAL i HIGH, z wygasłym ryzykiem
   liczonym jako otwarte) → `PASS` / `FAIL` z powodami / `PENDING`.
2. MCP w findings (oficjalne Go SDK, transport HTTP, trasa przez gateway): narzędzia `list_findings`,
   `get_finding`, `triage_finding` wywołują **te same przypadki użycia** co REST (tylko inny adapter).
3. OpenAPI dla każdego modułu (`api/<moduł>.yaml`), kontrakt sprawdzany testem.
4. Testy: werdykty bramki (PASS, FAIL, PENDING), MCP end-to-end, te same reguły co REST.

Gotowe, gdy: pełny scenariusz CI działa: skan → bramka PENDING → PASS/FAIL.

### Sesja 4: przegląd kodu, katalog reguł, poprawki ✅ (2026-12-20, gałąź `Rules`, PR #10)

Plan zakładał samą dokumentację; po przeglądzie (`/code-review`) sesja zamieniła się w rozbudowę skanera
i poprawki, a dokumentacja przeszła do sesji 5.

1. Przegląd ostatniego PR: `ci-gate.sh` ponawia 502/503/504 i pomija `.terraform/`, treść ponad 1 MiB = jasne 400.
2. Katalog 20 reguł zamiast 4 (pliki według obszaru AWS), każda z testem + i −, `examples/catalog` łamie każdą raz.
3. Przegląd sesji 1–2: rejestracja daje `viewer`, zdarzenia do 32 MiB z kontrolą rozmiaru w scanning,
   triage nie cofa `last_seen`, drobne poprawki bezpieczeństwa (`scripts/create-user.sh` dla CI i demo).

Gotowe, gdy: lint, `make test`, Bruno (57 żądań, 77 testów) i `ci-gate.sh` przechodzą na świeżym systemie. ✅

### Sesja 5: dokumentacja i domknięcie — bez nowych funkcji ✅ (2026-12-20, gałąź `Docs`)

1. 2 ADR-y (`docs/adr/`): outbox zamiast bezpośredniego REST, optimistic zamiast pessimistic locking.
2. Sprawozdanie (do 5 stron + diagramy C4): gdzie i jak spełniamy każde wymaganie, reguły z miejscem
   w kodzie i testem, wynik pytania badawczego, zmiany względem zgłoszenia.
3. README: scenariusz demo krok po kroku (curl albo skrypt).
4. Ostatnia aktualizacja dokumentów (`ignore/`), PR.

## Następny krok

Projekt kompletny na 4.0: PR gałęzi `Docs`, potem wersja do oddania na Delcie (repozytorium w organizacji
prowadzącego).

## Otwarte sprawy

- Na laptopie Go i `golangci-lint` są w `~/.local/go/bin` i `~/go/bin`; potrzebne tylko z `LOCAL=1`
  (domyślnie Makefile i hooki biorą narzędzia z kontenera).
- `ignore/` jest znowu poza gitem (`.gitignore`), lista pominięć przeniesiona do [POZA_ZAKRESEM.md](POZA_ZAKRESEM.md).
  Na laptopie folder trzeba skopiować ręcznie (w gicie był od `c96a320` do sesji 5).
- Prettier działa przez pre-commit (`pre-commit run prettier --files ...`).
- Hooki pre-commit (`go mod tidy`, lint) widzą też nieśledzone pliki: przy dzieleniu pracy na commity trzeba
  odłożyć pliki z późniejszych commitów, a `go.mod` dodać w commicie, który pierwszy używa nowej zależności.
