# gateway

> „Którędy wchodzi żądanie i czy wolno je przepuścić?”

Jedyne wejście do systemu (`localhost:8080`, jedyny port wystawiony w `docker-compose.yml`). Weryfikuje JWT
i kieruje żądania do modułów jako reverse proxy. Nie ma własnej bazy ani logiki domenowej.

## Powiązania

| Ścieżka       | Moduł                             | Zmienna        |
| ------------- | --------------------------------- | -------------- |
| `/auth/*`     | [auth](../auth/README.md)         | `AUTH_URL`     |
| `/scans/*`    | [scanning](../scanning/README.md) | `SCANNING_URL` |
| `/findings/*` | [findings](../findings/README.md) | `FINDINGS_URL` |
| `/gates/*`    | [policy](../policy/README.md)     | `POLICY_URL`   |
| `/internal/*` | **nie jest wystawione** (404)     | —              |

Token weryfikuje lokalnie wspólnym sekretem `JWT_SECRET` (ten sam, którym auth podpisuje), bez pytania auth.

## Reguły

- Każda trasa wymaga ważnego `Authorization: Bearer <token>` (401), poza publicznymi:
  `GET /health`, `POST /auth/register`, `POST /auth/login` i `GET /<moduł>/health`.
  Lista publicznych tras jest jawnie w [router.go](router.go).
- Nagłówki `X-User-Id` i `X-User-Permissions` przysłane przez klienta są **zawsze usuwane**; po weryfikacji
  gateway wstawia własne. Moduły czytają je przez [platform/identity](../platform/identity/identity.go).
- Token nie trafia do modułów, tylko tożsamość.
- Gateway nie sprawdza uprawnień: robi to każdy moduł dla swoich tras (403).

## Kod

[router.go](router.go) (trasy i proxy), [authenticate.go](authenticate.go) (JWT → nagłówki).
Start: [cmd/gateway](../../cmd/gateway/main.go).

## Testy

```sh
go test -race ./test/unit/gateway/...          # trasy, publiczne ścieżki, podrobione nagłówki
go test -race ./test/integration/gateway/...   # end-to-end: login, skan → znaleziska, triage, skan → bramka
```

Bruno: folder `bruno/5 Security`.
