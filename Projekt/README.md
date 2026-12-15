# Skaner bezpieczeństwa IaC

Opis projektu: [PROJEKT.md](PROJEKT.md).

## Uruchomienie

```sh
docker compose up --build
```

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
go test ./test/unit/...          # jednostkowe (bez Dockera)
go test ./test/integration/...   # integracyjne na prawdziwym Postgresie (testcontainers, wymaga Dockera)
```
