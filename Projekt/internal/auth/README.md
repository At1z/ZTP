# auth

> „Kim jest użytkownik i co mu wolno?”

Rejestracja, logowanie (JWT) i zarządzanie dostępem: role grupują uprawnienia, użytkownik dostaje uprawnienia
tylko przez role. Kod innych modułów sprawdza **uprawnienie**, nigdy nazwę roli.

## Powiązania

| Z kim                           | Kierunek | Jak                                        | Co                                                      |
| ------------------------------- | -------- | ------------------------------------------ | ------------------------------------------------------- |
| klient                          | → auth   | REST przez [gateway](../gateway/README.md) | rejestracja, logowanie, zarządzanie rolami              |
| [gateway](../gateway/README.md) | —        | wspólny sekret `JWT_SECRET`                | gateway sprawdza tokeny auth lokalnie, bez pytania auth |
| pozostałe moduły                | —        | uprawnienia w tokenie → nagłówki gatewaya  | `scans:*`, `findings:*`, `gates:read`                   |

Auth nie woła żadnego modułu. Uprawnienia trafiają do tokena przy logowaniu, więc zmiana ról działa od następnego
logowania (token żyje 10 minut).

## Role

| Rola                             | Uprawnienia                                                                                |
| -------------------------------- | ------------------------------------------------------------------------------------------ |
| `admin`                          | `iam:manage` (tylko zarządzanie dostępem)                                                  |
| `viewer` (każdy nowy użytkownik) | `scans:read`, `findings:read`, `gates:read`                                                |
| `analyst`                        | `scans:create`, `scans:read`, `findings:read`, `findings:triage`, `gates:read`             |
| `approver`                       | `scans:read`, `findings:read`, `findings:triage`, `findings:accept-critical`, `gates:read` |
| `ci`                             | `scans:create`, `scans:read`, `gates:read`                                                 |

Wbudowane role i uprawnienia tworzy [migracja](postgres/migrations/); późniejsze zmiany idą przez API.
Administrator powstaje przy pierwszym starcie z `ADMIN_LOGIN` / `ADMIN_PASSWORD` (lokalnie `admin` / `admin-password`).
Rejestracja daje tylko odczyt: skan dowolnego repozytorium rozwiązuje jego znaleziska, więc prawo do skanu
(`analyst`, `ci`) nadaje administrator (`PUT /auth/roles/{role}/users/{id}`, albo
[scripts/create-user.sh](../../scripts/create-user.sh)).

## Reguły

- Zawsze zostaje co najmniej jeden użytkownik z `iam:manage` (422). Zmiany IAM idą pod
  `pg_advisory_xact_lock`, więc dwa równoległe odebrania nie zostawią systemu bez administratora.
- Roli `viewer` nie da się usunąć (422), bo dostaje ją każdy nowy użytkownik.
- Nieznany login i złe hasło dają ten sam komunikat (401).
- Login: 3–32 znaki, małe litery, cyfry, `.`, `_`, `-`; hasło: 8–72 bajty (bcrypt).

Reguły i walidacja: [domain/domain.go](domain/domain.go), przypadki użycia: [app/service.go](app/service.go).

## API

Kontrakt: [api/auth.yaml](../../api/auth.yaml) (OpenAPI 3.0). Testy integracyjne sprawdzają z nim każdą odpowiedź,
a [test/unit/contract](../../test/unit/contract/routes_test.go) pilnuje, że opisuje dokładnie trasy z `router.go`.

| Metoda i ścieżka                                            | Uprawnienie  | Opis                                                    |
| ----------------------------------------------------------- | ------------ | ------------------------------------------------------- |
| `POST /auth/register` `{login, password}`                   | publiczne    | konto z rolą `viewer`                                   |
| `POST /auth/login` `{login, password}`                      | publiczne    | `{access_token, token_type: "Bearer", expires_in: 600}` |
| `GET /auth/users`                                           | `iam:manage` | użytkownicy z rolami                                    |
| `GET`, `POST /auth/roles`                                   | `iam:manage` | lista ról z uprawnieniami / nowa rola `{name}`          |
| `DELETE /auth/roles/{role}`                                 | `iam:manage` | usuwa rolę i jej przypisania                            |
| `PUT`, `DELETE /auth/roles/{role}/permissions/{permission}` | `iam:manage` | nadaje / odbiera uprawnienie roli                       |
| `PUT`, `DELETE /auth/roles/{role}/users/{userId}`           | `iam:manage` | nadaje / odbiera rolę użytkownikowi                     |
| `GET`, `POST /auth/permissions`                             | `iam:manage` | lista uprawnień / nowe uprawnienie `{name}`             |
| `DELETE /auth/permissions/{permission}`                     | `iam:manage` | usuwa uprawnienie ze wszystkich ról                     |
| `GET /auth/health`                                          | publiczne    | 200                                                     |

Błędy: 400 złe dane, 401 brak lub zły login, 403 brak uprawnienia, 404 brak zasobu, 409 duplikat,
422 naruszona reguła (np. usunięcie ostatniego administratora).

## Dane (schemat `auth`)

`users`, `roles`, `permissions`, `role_permissions`, `user_roles`.

## Kod

| Katalog                | Rola                                               |
| ---------------------- | -------------------------------------------------- |
| [domain/](domain/)     | model, walidacja, błędy reguł                      |
| [app/](app/)           | przypadki użycia i port `Store`                    |
| [postgres/](postgres/) | adapter `Store` + [migracje](postgres/migrations/) |
| [httpapi/](httpapi/)   | adapter REST                                       |

Start usługi: [cmd/auth](../../cmd/auth/main.go). Zmienne: `DATABASE_URL`, `JWT_SECRET`, `ADMIN_LOGIN`,
`ADMIN_PASSWORD`, `HTTP_ADDR`. Token podpisuje [platform/token](../platform/token/token.go).

## Testy

```sh
go test -race ./test/unit/auth/...
go test -race ./test/integration/auth/...   # m.in. TestConcurrentRemovalsKeepOneAdministrator
```

Bruno: folder `bruno/2 Auth`.
