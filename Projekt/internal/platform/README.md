# platform

Wspólna infrastruktura modułów, **bez logiki domenowej** i bez importów modułów (pilnuje `depguard`).
Każdy moduł używa tych pakietów zamiast pisać to samo u siebie.

| Pakiet                                 | Co daje                                                                                                                                |
| -------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| [apperr](apperr/apperr.go)             | rodzaje błędów: `Invalid`, `NotFound`, `Conflict`, `RuleViolation`, `Unauthenticated`, `Forbidden`, `Unavailable`                      |
| [httpjson](httpjson/httpjson.go)       | JSON w żądaniach i odpowiedziach; `WriteError` mapuje rodzaj błędu na 400/404/409/422/401/403/503, nieznany błąd to 500 bez szczegółów |
| [identity](identity/identity.go)       | tożsamość z nagłówków gatewaya, `RequirePermission("...")` (401 / 403)                                                                 |
| [token](token/token.go)                | wydawanie (auth) i weryfikacja (gateway) JWT HS256                                                                                     |
| [postgres](postgres/)                  | połączenie i migracje (każdy plik `NNN_*.sql` raz, we własnej transakcji, w schemacie modułu); `DB` z `InTx` dla store'ów modułów      |
| [httpserver](httpserver/httpserver.go) | serwer HTTP z łagodnym zamknięciem, wspólny `/health`                                                                                  |
| [config](config/config.go)             | zmienne środowiskowe (`Env`, `MustEnv`)                                                                                                |

Dzięki `apperr` + `httpjson` mapowanie błędów na kody HTTP jest napisane raz: handler nigdy nie wybiera
kodu sam, tylko przekazuje błąd z domeny.

Testy: `go test -race ./test/unit/platform/... ./test/integration/platform/...`.
