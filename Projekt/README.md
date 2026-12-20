# Skaner bezpieczeństwa IaC

System przyjmuje pliki Terraform, wykrywa naruszenia reguł bezpieczeństwa i zarządza znaleziskami
(deduplikacja, triage, bramka jakości dla CI). Stan prac i decyzje: [docs/STATUS.md](docs/STATUS.md).

## Uruchomienie

```sh
make up      # buduje i startuje całość w Dockerze
make down    # zatrzymuje (baza zostaje w wolumenie)
```

Bez `make`: `docker compose up --build`.

Gateway nasłuchuje na `http://localhost:8080` i jest jedynym wejściem do systemu.

```sh
curl http://localhost:8080/health        # gateway
curl http://localhost:8080/auth/health   # auth przez gateway
curl http://localhost:8080/findings/health
curl http://localhost:8080/scans/health
```

## Struktura

```
cmd/<usługa>/main.go   punkt wejścia usługi (gateway, auth, ...)
internal/<moduł>/      model, przypadki użycia i adaptery modułu
internal/platform/     wspólna infrastruktura (konfiguracja, serwer HTTP, Postgres)
test/unit/             testy jednostkowe (struktura jak w internal/)
test/integration/      testy integracyjne z prawdziwą bazą
```

## Testy

```sh
make test-unit          # jednostkowe (bez Dockera)
make test-integration   # integracyjne na prawdziwym Postgresie (testcontainers, wymaga Dockera)
make test               # wszystkie
```

## Makefile

`make` bez argumentów wypisuje wszystkie komendy:

| Komenda                                                | Co robi                                  |
| ------------------------------------------------------ | ---------------------------------------- |
| `make up` / `make down` / `make logs`                  | start, stop i logi systemu w Dockerze    |
| `make build`                                           | binarki usług do `bin/`                  |
| `make test`, `make test-unit`, `make test-integration` | testy (z `-race`)                        |
| `make lint` / `make fmt`                               | sprawdzenie / poprawienie formatu i lint |
| `make tidy`                                            | `go mod tidy`                            |

## CI (GitHub Actions)

Workflow `.github/workflows/ci-projekt.yml` uruchamia się przy każdym PR i pushu na `main`,
gdy zmienia się coś w `Projekt/`. Ma cztery równoległe zadania:

- **lint**: `go mod tidy -diff` i `golangci-lint` (ta sama konfiguracja co lokalnie),
- **unit**: `make test-unit`,
- **integration**: `make test-integration` (runner ma Dockera, testcontainers podnosi Postgresa),
- **build**: `docker compose build` (obrazy wszystkich usług się budują).

## Styl kodu i pre-commit

Format i lint wymusza `pre-commit` przy każdym commicie (konfiguracja w `../.pre-commit-config.yaml`):
Go przez `golangci-lint` (`gofumpt`, `goimports`, lintery w `.golangci.yml`),
Markdown, YAML i JSON przez Prettier, białe znaki według `.editorconfig`.

Granice architektury pilnuje `depguard` (część `make lint`): domena nie importuje `net/http`, `pgx`, `chi`
ani adapterów z `platform`, warstwa `app` nie zna HTTP ani bazy, moduły nie importują się nawzajem,
a `platform` i `gateway` nie importują modułów.

```sh
brew install golangci-lint && uv tool install pre-commit   # raz
pre-commit install                                         # raz, w katalogu repozytorium
pre-commit run --all-files                                 # ręcznie, na wszystkich plikach
golangci-lint fmt && golangci-lint run                     # sam Go, z katalogu Projekt
```

## Auth

Przy pierwszym starcie tworzony jest administrator z `ADMIN_LOGIN` / `ADMIN_PASSWORD`
(domyślnie `admin` / `admin-password`, tylko do lokalnego uruchomienia).

| Metoda i ścieżka                                            | Kto          | Opis                                                     |
| ----------------------------------------------------------- | ------------ | -------------------------------------------------------- |
| `POST /auth/register` `{login, password}`                   | każdy        | konto z rolą `analyst`                                   |
| `POST /auth/login` `{login, password}`                      | każdy        | JWT (`Bearer`, ważny 10 min) z uprawnieniami użytkownika |
| `GET /auth/users`                                           | `iam:manage` | użytkownicy z rolami                                     |
| `GET`, `POST /auth/roles`                                   | `iam:manage` | lista ról z uprawnieniami / nowa rola `{name}`           |
| `DELETE /auth/roles/{role}`                                 | `iam:manage` | usuwa rolę i jej przypisania                             |
| `PUT`, `DELETE /auth/roles/{role}/permissions/{permission}` | `iam:manage` | nadaje / odbiera uprawnienie roli                        |
| `PUT`, `DELETE /auth/roles/{role}/users/{userId}`           | `iam:manage` | nadaje / odbiera rolę użytkownikowi                      |
| `GET`, `POST /auth/permissions`                             | `iam:manage` | lista uprawnień / nowe uprawnienie `{name}`              |
| `DELETE /auth/permissions/{permission}`                     | `iam:manage` | usuwa uprawnienie ze wszystkich ról                      |

Błędy: 400 złe dane, 401 brak lub zły login, 403 brak uprawnienia, 404 brak zasobu,
409 duplikat, 422 naruszona reguła (np. usunięcie ostatniego administratora).

## Gateway i uwierzytelnianie

Gateway (`:8080`) weryfikuje JWT dla każdej trasy poza publicznymi
(`POST /auth/register`, `POST /auth/login`, `GET /auth/health`, `GET /health`).
Moduły nie dostają tokena, tylko nagłówki `X-User-Id` i `X-User-Permissions` ustawione
przez gateway. Te same nagłówki wysłane przez klienta są zawsze usuwane.

```sh
TOKEN=$(curl -s -X POST localhost:8080/auth/login \
  -d '{"login":"admin","password":"admin-password"}' | jq -r .access_token)
curl -H "Authorization: Bearer $TOKEN" localhost:8080/auth/roles
```

## Scanning

Przyjmuje **wszystkie** pliki IaC repozytorium (pełny skan), czyta zasoby parserem Terraform
(`hashicorp/hcl/v2`), uruchamia reguły i przez outbox wysyła zdarzenie `ScanCompleted` do findings.

| Metoda i ścieżka                                                           | Kto            | Opis                                  |
| -------------------------------------------------------------------------- | -------------- | ------------------------------------- |
| `POST /scans` + `Idempotency-Key` `{repository, files: [{path, content}]}` | `scans:create` | skan, 201 z naruszeniami i `Location` |
| `GET /scans/{id}`                                                          | `scans:read`   | zapisany skan z naruszeniami          |

| Reguła                    | Ważność  | Wykrywa                                                                                          |
| ------------------------- | -------- | ------------------------------------------------------------------------------------------------ |
| `S3_PUBLIC_ACL`           | CRITICAL | `acl = "public-read"` / `"public-read-write"` w `aws_s3_bucket` albo `aws_s3_bucket_acl`         |
| `SG_OPEN_TO_WORLD`        | HIGH     | ruch przychodzący z `0.0.0.0/0` / `::/0` (`ingress` w `aws_security_group`, osobne zasoby reguł) |
| `RDS_PUBLICLY_ACCESSIBLE` | HIGH     | `publicly_accessible = true` w `aws_db_instance` / `aws_rds_cluster_instance`                    |
| `EBS_UNENCRYPTED`         | MEDIUM   | `aws_ebs_volume` bez `encrypted = true`                                                          |

Wartości, których nie da się wyliczyć bez Terraforma (`var.x`, odwołania, funkcje), są „nieznane” i nigdy
nie są naruszeniem: skaner zgłasza tylko to, co potrafi udowodnić.

- **Idempotentność:** ten sam `Idempotency-Key` (w obrębie użytkownika) z tą samą treścią zwraca pierwszy skan
  (201 + `Idempotent-Replayed: true`), z inną treścią daje 409.
- **Outbox:** skan, naruszenia, klucz i zdarzenie zapisują się w jednej transakcji. Relay (w procesie scanning,
  co sekundę) wysyła zdarzenia do findings co najmniej raz; przy błędzie ponawia z rosnącą przerwą (1 s, 2 s, 4 s...
  do 1 min), odpowiedź 400 kończy ponawianie. Kilka relayów naraz nie wyśle tego samego zdarzenia
  (`FOR UPDATE SKIP LOCKED`).

Błędy: 400 złe dane (brak klucza, błąd składni z nazwą pliku i linią, nieobsługiwany plik), 401, 403,
404 brak skanu, 409 klucz użyty dla innej treści.

## Findings

Znalezisko to trwały obiekt między skanami: `open` → `acknowledged` → `accepted_risk`, a `resolved`
ustawia tylko system (gdy problemu nie ma w kolejnym pełnym skanie repozytorium).

| Metoda i ścieżka                                                                   | Kto                | Opis                                                   |
| ---------------------------------------------------------------------------------- | ------------------ | ------------------------------------------------------ |
| `GET /findings?repository=&status=&severity=`                                      | `findings:read`    | lista; wygasła akceptacja ryzyka liczy się jako `open` |
| `GET /findings/{id}`                                                               | `findings:read`    | jedno znalezisko, wersja w nagłówku `ETag`             |
| `PATCH /findings/{id}/status` + `If-Match: "<wersja>"` `{status, reason?, until?}` | `findings:triage`  | zmiana statusu (triage)                                |
| `POST /internal/events` `ScanCompleted`                                            | tylko sieć Dockera | przyjęcie wyników skanu od scanning (nie w gatewayu)   |

Przejścia przy triage: `open` → `acknowledged`; `open`/`acknowledged` → `accepted_risk` (wymaga `reason` i
`until` w przyszłości, CRITICAL tylko z `findings:accept-critical`); `accepted_risk` → `open` (odwołanie).

Błędy: 400 złe dane (brak `If-Match`, brak uzasadnienia), 409 nieaktualna wersja,
422 niedozwolone przejście (np. ręczne `resolved`, CRITICAL bez zatwierdzającego).

### Jak sprawdzić ręcznie

```sh
make up
curl -s -X POST localhost:8080/auth/register -d '{"login":"alice","password":"alice-password"}'
TOKEN=$(curl -s -X POST localhost:8080/auth/login \
  -d '{"login":"alice","password":"alice-password"}' | jq -r .access_token)

curl -s -X POST localhost:8080/scans -H "Authorization: Bearer $TOKEN" -H 'Idempotency-Key: commit-1' -d '{
    "repository":"acme/infra",
    "files":[{"path":"main.tf","content":"resource \"aws_s3_bucket\" \"logs\" {\n  acl = \"public-read\"\n}\n"}]}' | jq
sleep 2                                                     # relay dostarcza zdarzenie do findings

curl -s -H "Authorization: Bearer $TOKEN" localhost:8080/findings | jq
curl -s -X PATCH localhost:8080/findings/1/status -H "Authorization: Bearer $TOKEN" \
  -H 'If-Match: "1"' -d '{"status":"acknowledged"}'          # 200, wersja 2
curl -s -X PATCH localhost:8080/findings/1/status -H "Authorization: Bearer $TOKEN" \
  -H 'If-Match: "1"' -d '{"status":"acknowledged"}'          # 409: nieaktualna wersja
```

### Bruno

Kolekcja w `bruno/` (Bruno → Open Collection → wskaż folder `bruno`, środowisko `local`). Najpierw `make up`.
Runner przechodzi cały scenariusz: logowanie i role, skan z powtórką i błędami 400/409, znaleziska ze skanu,
triage z 400/409/422, rozwiązanie i ponowne otwarcie kolejnymi skanami, 401/403/404.
Żądania czytające znaleziska po skanie czekają 2 s na relay outboxa.

Bez aplikacji Bruno (CLI w kontenerze):

```sh
docker run --rm --network host -v "$PWD/bruno":/c -w /c node:22-alpine npx -y @usebruno/cli run --env local
```

Pytanie badawcze (50 równoległych PATCH z tą samą wersją):

```sh
go test -race -count=1 -v -run TestFiftyConcurrentTriagesSaveExactlyOne ./test/integration/findings/
```
