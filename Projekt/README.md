# Skaner bezpieczeństwa IaC

Opis projektu: [PROJEKT.md](PROJEKT.md).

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
gdy zmienia się coś w `Projekt/`. Ma trzy równoległe zadania:

- **lint**: `go mod tidy -diff` i `golangci-lint` (ta sama konfiguracja co lokalnie),
- **unit**: `make test-unit`,
- **integration**: `make test-integration` (runner ma Dockera, testcontainers podnosi Postgresa).

## Styl kodu i pre-commit

Format i lint wymusza `pre-commit` przy każdym commicie (konfiguracja w `../.pre-commit-config.yaml`):
Go przez `golangci-lint` (`gofumpt`, `goimports`, lintery w `.golangci.yml`),
Markdown, YAML i JSON przez Prettier, białe znaki według `.editorconfig`.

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
