# Skaner bezpieczeństwa IaC (projekt ZTP, cel: ocena 4.0)

System przyjmuje pliki Terraform, wykrywa naruszenia reguł bezpieczeństwa i zarządza znaleziskami
(deduplikacja, triage, bramka jakości dla CI). Go, chi, pgx, PostgreSQL, Docker Compose.

Pełny opis i wymagania na ocenę leżą lokalnie (poza gitem, `/ignore` w `.gitignore`) w `ignore/PROJEKT.md` i `ignore/WYMAGANIA.md`.
Czytaj je przed pracą nad nowym modułem.

Stan prac, decyzje i kolejne kroki: @docs/STATUS.md.

**Na koniec każdej sesji** (albo po skończeniu większego kroku) zaktualizuj ślad prac:

- `docs/STATUS.md`: co zrobione, nowe decyzje z uzasadnieniem, następne kroki,
- `ignore/PROJEKT.md`: opis modułów, przepływ, dane, odhaczone „Kolejne kroki” i wpis w „Dziennik prac”,
- `ignore/ZAKRES_PRAC.txt`: model, reguły i przypadki użycia modułów (oznacz `[ZROBIONE]`),
- `ignore/REALIZACJA_WYMAGAN.txt`: znaczniki `[x]` / `[~]` / `[ ]` przy wymaganiach,
- `docs/POZA_ZAKRESEM.md` (w gicie): to, co świadomie pominęliśmy,
- `ignore/ZGLOSZENIE.txt` i `ignore/WYMAGANIA.md` zostawiamy bez zmian (wysłane zgłoszenie i treść wymagań);
  wyjątek: checkboxy w `WYMAGANIA.md`.

## Komunikacja

- Odpowiadaj po polsku, prosto i krótko. Najpierw wniosek, potem szczegóły.
- Kod, komentarze, nazwy i komunikaty błędów API po angielsku.
- Nie commituj bez prośby. Projekt ma powstawać w wielu małych commitach.

## Architektura

Moduły: `gateway`, `auth`, `findings` (rdzeń, REST i MCP), `scanning`, `policy` (bez bazy).

```
cmd/<usługa>/main.go        start usługi: konfiguracja z env i złożenie zależności
internal/<moduł>/
  domain/                   model i reguły; bez pgx, chi, net/http
  app/                      przypadki użycia + porty (interfejsy, np. Store)
  postgres/                 adapter bazy + migrations/*.sql
  httpapi/                  adapter REST (findings ma też mcpapi/: adapter MCP)
internal/platform/          wspólna infrastruktura (bez logiki domenowej)
```

- **Najpierw moduł, w nim warstwy.** Nigdy wspólnych `internal/handlers`, `internal/services` itp.
- **Moduły nie importują się nawzajem** (pilnuje `depguard` w `.golangci.yml`; nowy moduł = nowa reguła tam) i nie czytają cudzych schematów w bazie. Komunikują się przez REST
  (albo outbox i zdarzenia).
- **Reguły w modelu domenowym, nie w serwisie.** Serwis wczytuje obiekt, wywołuje jego metodę i zapisuje
  wynik, np. `finding.AcceptRisk(...)` sam zwraca błąd przy niedozwolonym przejściu.
- Nazwy z języka dziedziny (finding, scan, violation, gate...), nie generyczne `Manager`, `Helper`, `Data`.
- Każdy moduł ma `internal/<moduł>/README.md`: odpowiedzialność, powiązania z innymi modułami (i co, gdy
  tamten nie działa), model i reguły z linkami do kodu, API, dane, testy. **Zmiana w module = aktualizacja jego
  README**; główny `README.md` tylko linkuje (mapa modułów, test od zera, narzędzia). Kontrakt wywołania
  między modułami opisuje moduł, który go udostępnia.
- `httpapi` dzielimy na pliki według zasobu: `router.go` (spis tras) oraz `<zasób>.go` z handlerami
  i ich typami żądań i odpowiedzi w tym samym pliku. Helpery trafiają do `params.go`.

### Błędy

Błędy domeny tworzymy przez `internal/platform/apperr` (`Invalid`, `NotFound`, `Conflict`, `RuleViolation`,
`Unauthenticated`, `Forbidden`), a `httpjson.WriteError` mapuje je na 400/404/409/422/401/403.
Nie mapuj kodów HTTP ręcznie w handlerach. Nieznany błąd to 500 bez szczegółów w odpowiedzi.

### Uwierzytelnianie i uprawnienia

- **Tylko gateway weryfikuje JWT.** Usuwa przysłane przez klienta nagłówki `X-User-*` i wstawia własne
  `X-User-Id` i `X-User-Permissions`. Moduły czytają je przez `internal/platform/identity`.
- Każda trasa w gatewayu jest domyślnie chroniona. Publiczne są wypisane jawnie w `internal/gateway/router.go`.
- Sprawdzaj **uprawnienie** (`identity.RequirePermission("findings:triage")`), nigdy nazwę roli.
- Tylko gateway ma port wystawiony w `docker-compose.yml`.

### Baza

- Jeden PostgreSQL, osobny schemat na moduł (`auth`, `scanning`, `findings`); policy nie ma bazy.
- Migracje: nowy plik `NNN_opis.sql` w `internal/<moduł>/postgres/migrations/`, uruchamiany przez
  `postgres.Migrate`. **Nigdy nie edytuj migracji, która już została zastosowana.**
- Zapytania z jawnym schematem (`auth.users`).
- Store modułu trzyma `platform/postgres.DB` (pula albo transakcja) i woła `db.InTx`; nie pisz własnego
  `querier` ani `pgx.BeginFunc`. Migracje: `postgres.EmbeddedMigrations(migrationFiles)`.

## Testy

Każda zmiana ma testy. Testy leżą **poza kodem**, w strukturze odwzorowującej `internal/`:

```
test/unit/<ścieżka jak w internal>/          szybkie, bez Dockera
test/integration/<ścieżka jak w internal>/   prawdziwy PostgreSQL (testcontainers)
```

- Testy z zewnątrz pakietu (`package <nazwa>_test`), tylko przez publiczne API.
- **Każda reguła domenowa:** test pozytywny i negatywny (unit).
- **Każdy przypadek użycia:** test integracyjny przez HTTP (kontrakt) na prawdziwej bazie.
- Integracyjne: `TestMain` woła `testdb.Main(m)`, a każdy test dostaje własną bazę przez `testdb.NewPool(t)`
  i może mieć `t.Parallel()`. Moduły na potrzeby testów startują `test/integration/<moduł>server`.
- Żądania HTTP w testach kontraktu idą przez `test/integration/apitest` (`Call`, `Response.Expect`, `Decode`);
  pakiet testów ma tylko krótki wrapper `call` ze swoją sygnaturą.
- Nazwy testów opisują zachowanie: `TestLastAdministratorCannotLoseIAMPermission`.

**Kontrakt:** każdy nowy lub zmieniony endpoint (trasa, kod statusu, pole odpowiedzi) zmieniamy też
w `api/<moduł>.yaml`. Pakiet testów integracyjnych modułu woła w `TestMain` `apitest.UseContract("<moduł>", ...)`,
więc każda odpowiedź jest sprawdzana z kontraktem, a `test/unit/contract` porównuje kontrakt z trasami routera.

Każdy nowy lub zmieniony endpoint uzupełniamy też w kolekcji Bruno (`bruno/<n> <Moduł>/`): żądanie z testami
statusu i treści, tak żeby Runner przechodził cały scenariusz od góry do dołu.

## Narzędzia

```sh
make up / make down          # cały system w Dockerze (gateway: localhost:8080)
make test-unit               # testy jednostkowe
make test-integration        # testy integracyjne (wymaga Dockera)
make lint / make fmt         # golangci-lint: format (gofumpt, goimports) + lintery
make                         # lista wszystkich komend
```

- **Przed uznaniem pracy za skończoną: `make lint && make test`** (albo całość: `make check`).
- Cele Makefile i hooki Go idą przez kontener z narzędziami (`scripts/toolbox.sh`); `LOCAL=1` używa
  narzędzi z komputera (szybciej, gdy Go jest zainstalowane).
- Formatowanie: `.editorconfig` (LF, taby w Go, 2 spacje w YAML/MD/JSON), Go przez `golangci-lint fmt`,
  Markdown, YAML i JSON przez Prettier. Pilnuje tego pre-commit (`../.pre-commit-config.yaml`).
- Nie wyłączaj linterów; `//nolint` tylko konkretny i z uzasadnieniem.
- CI: `.github/workflows/ci-projekt.yml` puszcza lint, unit, integration, build i e2e (system w Dockerze
  i `scripts/ci-gate.sh`) przy PR i pushu na `main`.
