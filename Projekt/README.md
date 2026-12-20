# Skaner bezpieczeństwa IaC

System przyjmuje pliki Terraform, wykrywa naruszenia reguł bezpieczeństwa i zarządza znaleziskami
(deduplikacja, triage, bramka jakości dla CI).

- [Sprawozdanie](docs/SPRAWOZDANIE.md): wymagania, reguły z miejscem w kodzie i testem, pytanie badawcze, diagramy C4
- ADR: [0001 outbox zamiast bezpośredniego REST](docs/adr/0001-outbox-zamiast-bezposredniego-rest.md),
  [0002 optimistic zamiast pessimistic locking](docs/adr/0002-optimistic-zamiast-pessimistic-locking.md)
- Stan prac i decyzje: [docs/STATUS.md](docs/STATUS.md)
- Świadomie poza zakresem: [docs/POZA_ZAKRESEM.md](docs/POZA_ZAKRESEM.md)

## Jak przetestować wszystko

```sh
make check
```

**Wystarczy Docker.** Na komputerze potrzebne są tylko:

- **Docker**, uruchomiony i działający bez `sudo` (`docker ps` jako zwykły użytkownik, instalacja niżej),
- **`make`** (na Linuxie i macOS zwykle jest; bez niego: `scripts/toolbox.sh`, wystarczy bash).

**Najlepiej testować na Linuxie**: projekt powstawał i był sprawdzany na Ubuntu 24.04 LTS. Na macOS i Windows
(przez WSL2) też się da, po krokach z sekcji [Docker](#docker) niżej.

Nie trzeba instalować Go, golangci-lint, curl, jq, Node ani Bruno: ma je obraz
[scripts/toolbox.Dockerfile](scripts/toolbox.Dockerfile), który [scripts/toolbox.sh](scripts/toolbox.sh) buduje sam.
Przez niego idą wszystkie cele Makefile z testami i narzędziami (`check`, `test`, `test-unit`,
`test-integration`, `e2e`, `lint`, `fmt`, `tidy`, `build`); `up`, `down` i `logs` wołają samo `docker compose`.
Tylko do commitowania trzeba mieć lokalnie program `pre-commit` (narzędzia Go hooków też idą przez kontener),
patrz [Styl kodu i pre-commit](#styl-kodu-i-pre-commit).

`make check` po kolei:

1. `make lint`: formatowanie, lintery i testy architektoniczne (`depguard`),
2. `make test`: testy jednostkowe i integracyjne z `-race`; integracyjne na prawdziwym PostgreSQL
   (testcontainers), moduły w procesie testu, także end-to-end przez gateway i MCP,
3. `make e2e`: cały system na prawdziwych kontenerach z `docker-compose.yml`, na pustej bazie i porcie 18080
   (nie rusza systemu z `make up`): użytkownik CI, bramka na `examples/insecure` (`FAIL`) i `examples/secure`
   (`PASS`), cała kolekcja Bruno. Po wszystkim kontenery są usuwane (`KEEP=1 make e2e` je zostawia).

Zatrzymuje się na pierwszym błędzie. Pierwsze uruchomienie pobiera obrazy i moduły Go (kilka minut),
kolejne biorą je z pamięci podręcznej (moduły i cache Go w wolumenie `iacscanner-toolbox-cache`).

Jak to działa: kontener z narzędziami dostaje gniazdo Dockera z komputera, więc kontenery testów i e2e stają
obok niego. Nie używa sieci komputera: testcontainers łączy się z bazą przez `host.docker.internal`,
a e2e dołącza kontener z narzędziami i Bruno do sieci systemu i woła `http://gateway:8080`. Repozytorium jest
zamontowane pod tą samą ścieżką co na komputerze, a na Linuxie kontener działa jako bieżący użytkownik
(pliki z `make fmt` czy `make build` są twoje).

Dowolna komenda w kontenerze: `scripts/toolbox.sh go test ./test/unit/scanning/...`.

### Docker

**Linux** (zalecany, sprawdzone na Ubuntu 24.04 LTS): Docker Engine z Compose, <https://docs.docker.com/engine/install/>, potem praca bez `sudo`:

```sh
sudo usermod -aG docker $USER   # wyloguj się i zaloguj ponownie
docker ps                       # ma działać bez sudo
sudo apt install make           # jeśli nie ma
```

**macOS**: [Docker Desktop](https://docs.docker.com/desktop/setup/install/mac-install/), uruchomiony, i `make`
(`xcode-select --install`, jeśli nie ma). Gniazda Dockera nie trzeba ustawiać: Docker Desktop sam podstawia je
kontenerowi z narzędziami.

**Windows**: tylko przez WSL2, z terminala Ubuntu (skrypty są w bashu, PowerShell i cmd nie zadziałają).

1. W PowerShellu jako administrator: `wsl --install` (instaluje Ubuntu), restart.
2. [Docker Desktop](https://docs.docker.com/desktop/setup/install/windows-install/) z backendem WSL2,
   w Settings → Resources → WSL integration włączone Ubuntu (albo Docker Engine w Ubuntu, jak na Linuxie).
3. W terminalu Ubuntu: `sudo apt install make git`, repozytorium sklonowane do systemu plików WSL
   (np. `~/Repos`), **nie** na `/mnt/c/...` (wolne montowanie i złe uprawnienia plików).

Na macOS i Windows `make check` nie był uruchamiany; gdy coś nie działa, najpewniej sieć (testcontainers
łączy się przez `host.docker.internal`) albo dostęp do gniazda Dockera w kontenerze.

### Bez kontenera z narzędziami (`LOCAL=1`)

`LOCAL=1 make check` (albo `LOCAL=1 make test`, `LOCAL=1 git commit` dla hooków) używa narzędzi zainstalowanych
na komputerze zamiast kontenera; tak działa CI, które samo instaluje Go. Potrzebne są wtedy:

| Narzędzie     | Wersja                       | Do czego                                                        |
| ------------- | ---------------------------- | --------------------------------------------------------------- |
| Docker        | jak wyżej                    | `make test-integration` (testcontainers), `make e2e`, `make up` |
| Go            | 1.27.3 lub nowszy (`go.mod`) | `make test`, `make lint`, `make build`, pre-commit              |
| golangci-lint | v2.16.0 (jak w CI)           | `make lint`, pre-commit                                         |
| `curl`, `jq`  | dowolna                      | skrypty w `scripts/`                                            |

Instalacja (Linux z `apt`):

```sh
# Go: https://go.dev/dl/
curl -LO https://go.dev/dl/go1.27.3.linux-amd64.tar.gz
sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf go1.27.3.linux-amd64.tar.gz
export PATH="$PATH:/usr/local/go/bin:$HOME/go/bin"   # dopisz do ~/.zshrc albo ~/.bashrc

# golangci-lint (inne sposoby: https://golangci-lint.run/welcome/install/)
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0

sudo apt install curl jq
```

Co pobiera się samo przy pierwszym uruchomieniu:

| Co                                                                | Skąd                              | Kto pobiera                         |
| ----------------------------------------------------------------- | --------------------------------- | ----------------------------------- |
| `golang:1.27-bookworm`, `docker:cli`, `golangci-lint` (narzędzia) | public.ecr.aws, Docker Hub        | `scripts/toolbox.sh` (każdy `make`) |
| zależności Go (chi, pgx, testcontainers, SDK MCP…)                | proxy.golang.org                  | `go test`, `go build`               |
| `postgres:17-alpine`                                              | public.ecr.aws (kopia Docker Hub) | testcontainers, `docker compose`    |
| `golang:1.27-alpine` (build), `distroless/static` (obraz usług)   | public.ecr.aws, gcr.io            | `docker compose up --build`         |
| `node:22-alpine` i `@usebruno/cli`                                | Docker Hub, npm                   | `make e2e`                          |

- `LOCAL=1 make test-unit` potrzebuje tylko Go; Docker nie jest potrzebny.
- `make test-integration` stawia własny kontener PostgreSQL, nie potrzebuje `make up` i nie używa jego bazy.
- Docker rootless albo Podman: ustaw `DOCKER_HOST` (dla `make check`: `DOCKER_SOCKET` na ścieżkę gniazda),
  a gdy kontener sprzątający testcontainers (Ryuk) nie startuje, `TESTCONTAINERS_RYUK_DISABLED=true` (tak jest w CI).
- `make e2e` używa portu 18080 (`E2E_PORT=... make e2e`, żeby zmienić), `make up` portu 8080.

## Uruchomienie

```sh
make up      # buduje i startuje całość w Dockerze, czeka aż usługi odpowiedzą
make down    # zatrzymuje (baza zostaje w wolumenie)
```

Bez `make`: `docker compose up --build`. Gateway nasłuchuje na `http://localhost:8080` i jest jedynym wejściem.

## Moduły

```
Analityk / CI ──REST──► gateway ──► auth          (konta, role, JWT)
                           │
                           ├──► scanning ──outbox──REST──► findings   (skan → znaleziska, triage)
                           │                                  ▲
                           └──► findings (REST i MCP) ────────┘
                           └──► policy ──REST──► findings             (bramka PASS / FAIL / PENDING)
```

| Moduł                                           | Za co odpowiada                                                    | Baza (schemat) |
| ----------------------------------------------- | ------------------------------------------------------------------ | -------------- |
| [gateway](internal/gateway/README.md)           | jedyne wejście, weryfikacja JWT, tożsamość w nagłówkach `X-User-*` | —              |
| [auth](internal/auth/README.md)                 | rejestracja, logowanie, role i uprawnienia                         | `auth`         |
| [scanning](internal/scanning/README.md)         | parsowanie Terraform, reguły, idempotentne skany, outbox           | `scanning`     |
| [findings](internal/findings/README.md) (rdzeń) | cykl życia znaleziska, deduplikacja, triage; REST i serwer MCP     | `findings`     |
| [policy](internal/policy/README.md)             | werdykt bramki jakości dla skanu                                   | —              |
| [platform](internal/platform/README.md)         | wspólna infrastruktura: błędy → HTTP, tożsamość, JWT, migracje     | —              |

| Połączenie             | Protokół                                | Co płynie                                        | Opis                                                                  |
| ---------------------- | --------------------------------------- | ------------------------------------------------ | --------------------------------------------------------------------- |
| klient → gateway       | REST, `Authorization: Bearer`           | wszystkie żądania                                | [gateway](internal/gateway/README.md)                                 |
| asystent AI → findings | MCP (Streamable HTTP) przez gateway     | `list_findings`, `get_finding`, `triage_finding` | [findings](internal/findings/README.md#mcp)                           |
| gateway → moduły       | REST, `X-User-Id`, `X-User-Permissions` | żądanie bez tokena, z tożsamością                | [gateway](internal/gateway/README.md#reguły)                          |
| scanning → findings    | REST z outboxa, co najmniej raz         | `ScanCompleted` z naruszeniami pełnego skanu     | [findings](internal/findings/README.md#przyjęcie-skanu)               |
| policy → findings      | REST                                    | czy skan przetworzony, znaleziska wg statusu     | [findings](internal/findings/README.md#podsumowanie-skanu-dla-bramki) |

Moduły nie importują się nawzajem i nie czytają cudzych schematów; dostępne są tylko z sieci Dockera.

## Kontrakty

Każdy moduł ma kontrakt OpenAPI w [api/](api/) (`auth`, `scanning`, `findings`, `policy`; wspólne błędy
w `common.yaml`). Kontrakt jest sprawdzany na dwa sposoby:

- **każda odpowiedź w testach integracyjnych** przechodzi walidację z kontraktem (`apitest.UseContract`):
  nieopisany endpoint, nieopisany kod statusu albo treść niezgodna ze schematem (np. zmieniona nazwa pola,
  bo schematy nie dopuszczają nieznanych pól) wywala test,
- **test zgodności tras** ([test/unit/contract](test/unit/contract/routes_test.go)): kontrakt opisuje dokładnie
  te trasy, które serwują routery modułów, ani jednej więcej czy mniej.

Podgląd: dowolny edytor OpenAPI, np. `docker run --rm -p 8081:8080 -e SWAGGER_JSON=/api/findings.yaml
-v "$PWD/api":/api swaggerapi/swagger-ui` i `http://localhost:8081`.

## Demo w 5 poleceniach

Tak, jak używa systemu pipeline CI: skan wszystkich plików `.tf` z folderu, czekanie na werdykt bramki,
kod wyjścia 0 (`PASS`), 1 (`FAIL`) albo 2 (błąd). Wymaga `curl` i `jq`.

```sh
make up
scripts/create-user.sh ci-bot ci-bot-password ci          # rejestracja + rola ci (skan i bramka)
export SCANNER_LOGIN=ci-bot SCANNER_PASSWORD=ci-bot-password

scripts/ci-gate.sh demo/infra examples/insecure   # FAIL (1): publiczny kubełek S3 (CRITICAL), SSH z internetu (HIGH)
scripts/ci-gate.sh demo/infra examples/secure     # PASS (0): te same zasoby naprawione, znaleziska są resolved
```

Wynik pierwszego skanu:

```
scan …: 3 violation(s)
gate: FAIL
  - 1 unresolved CRITICAL finding(s) (open or acknowledged), at most 0 allowed: fix them and scan again, or accept the risk
  - 1 unresolved HIGH finding(s) (open or acknowledged), at most 0 allowed: fix them and scan again, or accept the risk
```

[examples/catalog](examples/catalog/main.tf) łamie każdą z 20 reguł skanera raz
(`scripts/ci-gate.sh demo/catalog examples/catalog`: 20 naruszeń, `FAIL`). Triage, akceptację ryzyka, konflikt
wersji i MCP pokazuje scenariusz poniżej albo kolekcja Bruno.

## Jak przetestować system od zera

1. Start i konto. Rejestracja daje tylko odczyt (rola `viewer`), więc rolę `analyst` (skan i triage) nadaje
   administrator; [scripts/create-user.sh](scripts/create-user.sh) robi oba kroki:

   ```sh
   make up
   G=http://localhost:8080
   scripts/create-user.sh tester tester-password analyst
   TOKEN=$(curl -s -X POST $G/auth/login -d '{"login":"tester","password":"tester-password"}' | jq -r .access_token)
   ```

   Token żyje 10 minut, potem zaloguj się ponownie.

2. Plik Terraform z problemami, np. `~/moje-infra/main.tf`:

   ```hcl
   resource "aws_s3_bucket" "logs" {
     acl = "public-read"            # CRITICAL
   }

   resource "aws_security_group" "web" {
     ingress {
       cidr_blocks = ["0.0.0.0/0"]  # HIGH
     }
   }
   ```

3. Skan wszystkich plików `.tf` z folderu:

   ```sh
   cd ~/moje-infra
   PAYLOAD=$(find . -name '*.tf' | sed 's|^\./||' | sort | while read -r f; do
     jq -n --arg p "$f" --rawfile c "$f" '{path: $p, content: $c}'
   done | jq -s --arg repo moje/infra '{repository: $repo, files: .}')

   curl -s -X POST $G/scans -H "Authorization: Bearer $TOKEN" \
     -H "Idempotency-Key: $(date +%s)" -d "$PAYLOAD" | jq
   ```

   Ten sam `Idempotency-Key` drugi raz zwróci ten sam skan (`Idempotent-Replayed: true`), a z inną treścią 409.

4. Znaleziska (relay dostarcza skan do findings w około sekundę):

   ```sh
   curl -s "$G/findings?repository=moje/infra" -H "Authorization: Bearer $TOKEN" \
     | jq -r '.[] | "#\(.id) \(.status) \(.severity) \(.resource) v\(.version)"'
   ```

5. Triage z wersją (optimistic locking):

   ```sh
   curl -s -X PATCH $G/findings/1/status -H "Authorization: Bearer $TOKEN" \
     -H 'If-Match: "1"' -d '{"status":"acknowledged"}'   # 200, wersja 2
   curl -s -X PATCH $G/findings/1/status -H "Authorization: Bearer $TOKEN" \
     -H 'If-Match: "1"' -d '{"status":"acknowledged"}'   # 409: nieaktualna wersja
   ```

6. Napraw plik (np. `acl = "private"`), powtórz krok 3 z nowym kluczem i krok 4: naprawiony problem ma status
   `resolved`, który ustawia tylko system.

7. Bramka jakości dla skanu (`id` z kroku 3): `PASS`, `FAIL` z powodami albo `PENDING`, dopóki skan nie dotrze
   do findings:

   ```sh
   curl -s $G/gates/<scan-id> -H "Authorization: Bearer $TOKEN" | jq
   ```

   Całość tak, jak w pipeline (skan, czekanie na werdykt, kod wyjścia 0 = `PASS`, 1 = `FAIL`):

   ```sh
   SCANNER_LOGIN=tester SCANNER_PASSWORD=tester-password scripts/ci-gate.sh moje/infra examples/insecure
   ```

Zarządzanie rolami (np. rola `approver` do akceptowania ryzyka CRITICAL) opisuje [auth](internal/auth/README.md).

### Bruno

Kolekcja w `bruno/` przechodzi cały scenariusz od góry do dołu: konta i role, skany z powtórką i błędami,
znaleziska ze skanu, triage z 400/409/422, rozwiązanie i ponowne otwarcie kolejnymi skanami, 401/403/404,
bramka (PENDING, FAIL, PASS po poprawce, skan zastąpiony = FAIL), narzędzia MCP z tymi samymi regułami.
Aplikacja: Open Collection → folder `bruno`, środowisko `local`, Runner. Bez aplikacji:

```sh
docker run --rm --network host -v "$PWD/bruno":/c -w /c node:22-alpine npx -y @usebruno/cli run --env local
# macOS, Windows: zamiast --network host dodaj --env-var baseUrl=http://host.docker.internal:8080
```

## Testy

```sh
make test-unit          # jednostkowe (bez Dockera)
make test-integration   # integracyjne na prawdziwym Postgresie (testcontainers, wymaga Dockera)
make test               # wszystkie
make e2e                # cały system w kontenerach: bramka FAIL / PASS, kolekcja Bruno
make check              # lint + test + e2e, narzędzia z kontenera (wystarczy Docker)
LOCAL=1 make check      # to samo na narzędziach zainstalowanych lokalnie
```

Testy leżą w `test/unit/` i `test/integration/` w strukturze jak `internal/`; polecenia dla jednego modułu
są w jego README. Pytanie badawcze (50 równoległych zmian tej samej wersji) opisuje [findings](internal/findings/README.md#testy).

## Struktura

```
cmd/<usługa>/main.go   punkt wejścia usługi: konfiguracja z env i złożenie zależności
internal/<moduł>/      domain (model i reguły), app (przypadki użycia, porty), adaptery; README modułu
internal/platform/     wspólna infrastruktura
test/unit/             testy jednostkowe
test/integration/      testy integracyjne
api/                   kontrakty OpenAPI modułów
bruno/                 kolekcja żądań
scripts/ci-gate.sh     skan + czekanie na bramkę, tak jak w pipeline
scripts/create-user.sh konto z rolą (rejestracja + nadanie roli przez administratora)
examples/              przykładowy Terraform: insecure (FAIL) i secure (PASS)
```

## Narzędzia

| Komenda                                                | Co robi                                  |
| ------------------------------------------------------ | ---------------------------------------- |
| `make up` / `make down` / `make logs`                  | start, stop i logi systemu w Dockerze    |
| `make build`                                           | binarki usług do `bin/`                  |
| `make test`, `make test-unit`, `make test-integration` | testy (z `-race`)                        |
| `make lint` / `make fmt`                               | sprawdzenie / poprawienie formatu i lint |
| `make tidy`                                            | `go mod tidy`                            |

`make` bez argumentów wypisuje wszystkie komendy.

### CI (GitHub Actions)

Workflow `.github/workflows/ci-projekt.yml` uruchamia się przy każdym PR i pushu na `main`, gdy zmienia się coś
w `Projekt/`. Pięć równoległych zadań: **lint** (`go mod tidy -diff`, `golangci-lint`), **unit**,
**integration** (runner ma Dockera dla testcontainers), **build** (`docker compose build`) i **e2e**
(cały system w Dockerze, [scripts/ci-gate.sh](scripts/ci-gate.sh) na `examples/insecure` → `FAIL`
i `examples/secure` → `PASS`).

### Styl kodu i pre-commit

Format i lint wymusza `pre-commit` przy każdym commicie (`../.pre-commit-config.yaml`): Go przez `golangci-lint`
(`gofumpt`, `goimports`, lintery w `.golangci.yml`), Markdown, YAML i JSON przez Prettier, białe znaki według
`.editorconfig`. Hooki Go uruchamiają narzędzia z kontenera ([scripts/toolbox.sh](scripts/toolbox.sh)), więc
wystarczy Docker; `LOCAL=1 git commit` bierze `go` i `golangci-lint` z `PATH`. Sam `pre-commit` instaluje się
lokalnie (niżej), a Prettier pobiera on sam.

Granice architektury pilnuje `depguard` (część `make lint`): domena nie importuje `net/http`, `pgx`, `chi` ani
adapterów z `platform`, warstwa `app` nie zna HTTP ani bazy, moduły nie importują się nawzajem,
a `platform` i `gateway` nie importują modułów.

```sh
uv tool install pre-commit    # raz
pre-commit install            # raz, w katalogu repozytorium
pre-commit run --all-files    # ręcznie, na wszystkich plikach
```
