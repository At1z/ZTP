# Stan prac

Ostatnia aktualizacja: 2026-12-16, gałąź `findings`.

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

## Decyzje (materiał do sprawozdania)

| Decyzja                                                                                         | Dlaczego                                                                                                  |
| ----------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| JWT bez Redisa, ważny 10 min                                                                    | weryfikacja bez pytania auth i bez dodatkowej usługi; cena: zmiana ról działa od następnego logowania     |
| JWT weryfikuje tylko gateway, moduły czytają `X-User-*`                                         | weryfikacja w jednym miejscu; moduły dostępne tylko z sieci Dockera                                       |
| RBAC: users, roles, permissions, role_permissions, user_roles                                   | uprawnienia tylko przez role, kod sprawdza uprawnienie, nie rolę                                          |
| Role: `admin` (tylko `iam:manage`), `analyst`, `approver` (`findings:accept-critical`), `ci`    | najmniejsze uprawnienia; „CRITICAL akceptuje tylko approver” sprawdzane przez uprawnienie                 |
| Zawsze zostaje ≥1 użytkownik z `iam:manage` (422)                                               | inaczej nikt nie mógłby już zmienić ról; zmiany IAM pod blokadą `pg_advisory_xact_lock`, test współbieżny |
| Roli `analyst` nie da się usunąć (422)                                                          | dostaje ją każdy nowy użytkownik                                                                          |
| Własny prosty mechanizm migracji zamiast biblioteki                                             | ok. 50 linii, każdy plik w transakcji i tylko raz                                                         |
| Kolejność błędów triage: 400 → 409 → 422                                                        | najpierw złe dane, potem nieaktualna wersja; reguł nie sprawdzamy na stanie, którego klient nie widział   |
| Wersja rośnie tylko przy zmianie statusu, nie przy `last_seen`                                  | kolejny skan z tym samym problemem nie unieważnia wersji, którą analityk właśnie ogląda                   |
| Wygasłe ryzyko: liczone jako `open` przy odczycie, zapisywane przy następnej zmianie lub skanie | bez schedulera; reguła w jednym miejscu (`Finding.EffectiveStatus`), filtr `status` liczony w Go          |
| Fingerprint liczy findings (`sha256(rule, file, resource)`), unikalny w repozytorium            | deduplikacja to odpowiedzialność findings; scanning wysyła tylko naruszenia                               |
| Starszy skan dostarczony po nowszym nie zmienia znalezisk (`superseded`)                        | outbox z ponowieniami może zmienić kolejność; inaczej stary skan „naprawiałby” nowe problemy              |
| Przyjęcie skanu pod `pg_advisory_xact_lock(repozytorium)` + `FOR UPDATE`                        | dwa skany tego samego repo nie tworzą duplikatów; triage w trakcie skanu dostaje 409                      |
| `/internal/events` bez tożsamości, chronione tylko siecią Dockera                               | gateway tego nie wystawia (test), moduły nie mają portów na zewnątrz                                      |
| `depguard` jako testy architektoniczne                                                          | działa w istniejącym `make lint`, pre-commit i CI, bez osobnego frameworka                                |

## Zmiany względem pierwotnego planu (naniesione w `ignore/PROJEKT.md` i `ignore/ZAKRES_PRAC.txt`)

- Auth ma rejestrację i API do zarządzania rolami (plan zakładał tylko seed).
- Pełny RBAC zamiast tabeli `users` z rolą.
- JWT weryfikuje tylko gateway (plan: gateway i moduły).
- MCP ma przechodzić przez gateway (plan: bezpośrednio do findings).
- `ignore/ZGLOSZENIE.txt` nie wspomina o administratorze i rejestracji (zgłoszenie już wysłane, nie zmieniamy).

## Plan na resztę projektu

4 sesje. Kolejność wynika z zależności: scanning wysyła wyniki do findings, a policy pyta findings,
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

### Sesja 2: scanning + outbox — zamyka komunikację między modułami i niezawodność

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

### Sesja 3: policy + MCP — zamyka 4.0 w kodzie

1. policy (bez bazy): progi z konfiguracji (env), `GET /gates/{scanId}` → pyta findings
   (`GET /internal/...`: czy skan przetworzony, liczby otwartych CRITICAL i HIGH, z wygasłym ryzykiem
   liczonym jako otwarte) → `PASS` / `FAIL` z powodami / `PENDING`.
2. MCP w findings (oficjalne Go SDK, transport HTTP, trasa przez gateway): narzędzia `list_findings`,
   `get_finding`, `triage_finding` wywołują **te same przypadki użycia** co REST (tylko inny adapter).
3. OpenAPI dla każdego modułu (`api/<moduł>.yaml`), kontrakt sprawdzany testem.
4. Testy: werdykty bramki (PASS, FAIL, PENDING), MCP end-to-end, te same reguły co REST.

Gotowe, gdy: pełny scenariusz CI działa: skan → bramka PENDING → PASS/FAIL.

### Sesja 4: dokumentacja i domknięcie — bez nowych funkcji

1. 2 ADR-y (`docs/adr/`): outbox zamiast bezpośredniego REST, optimistic zamiast pessimistic locking.
2. Sprawozdanie (do 5 stron + diagramy C4): gdzie i jak spełniamy każde wymaganie, reguły z miejscem
   w kodzie i testem, wynik pytania badawczego, zmiany względem zgłoszenia.
3. README: scenariusz demo krok po kroku (curl albo skrypt).
4. Przegląd całości (`/code-review`), porządki, ostatnia aktualizacja dokumentów.
5. Opcjonalnie, jeśli zostanie czas: klient `cmd/scanctl` + przykład użycia w GitHub Actions.

## Następny krok

Sesja 2: scanning + outbox. Kontrakt zdarzenia, którego oczekuje findings (`POST /internal/events`):
`{event_id, type: "ScanCompleted", scan_id, repository, scanned_at, violations: [{rule_id, severity, file,
resource, message}]}`; odpowiedź 200 `{outcome: applied | duplicate | superseded}` (każde 200 = relay może
oznaczyć wiersz outbox jako wysłany), 400 = zdarzenie złe, ponawianie nic nie da.

## Otwarte sprawy

- Endpoint dla policy (`GET /internal/...`: czy skan przetworzony, liczby otwartych CRITICAL/HIGH) w sesji 3.
- Prettier nie jest zainstalowany lokalnie (pre-commit też nie): tabele w Markdownie wyrównane ręcznie.
