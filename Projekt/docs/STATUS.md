# Stan prac

Ostatnia aktualizacja: 2026-12-15, gałąź `Gateway-Auth`.

## Zrobione

- [x] Szkielet: `cmd/`, `internal/`, `test/`, Dockerfile (jeden dla wszystkich usług), `docker-compose.yml`.
- [x] **auth**: rejestracja (rola `analyst`), logowanie (JWT HS256, 10 min), zarządzanie rolami
      i uprawnieniami (`iam:manage`), administrator tworzony przy pierwszym starcie z `ADMIN_LOGIN` / `ADMIN_PASSWORD`.
- [x] **gateway**: reverse proxy, weryfikacja JWT, nagłówki `X-User-*`, trasy domyślnie chronione.
- [x] **platform**: `apperr`, `httpjson`, `identity`, `token`, `postgres` (połączenie + migracje),
      `httpserver`, `config`.
- [x] Testy unit + integracyjne (w tym end-to-end gateway → auth → Postgres), przechodzą z `-race`.
- [x] `.editorconfig`, golangci-lint, Prettier, pre-commit, Makefile, GitHub Actions.

## Decyzje (materiał do sprawozdania)

| Decyzja                                                                                      | Dlaczego                                                                                                  |
| -------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| JWT bez Redisa, ważny 10 min                                                                 | weryfikacja bez pytania auth i bez dodatkowej usługi; cena: zmiana ról działa od następnego logowania     |
| JWT weryfikuje tylko gateway, moduły czytają `X-User-*`                                      | weryfikacja w jednym miejscu; moduły dostępne tylko z sieci Dockera                                       |
| RBAC: users, roles, permissions, role_permissions, user_roles                                | uprawnienia tylko przez role, kod sprawdza uprawnienie, nie rolę                                          |
| Role: `admin` (tylko `iam:manage`), `analyst`, `approver` (`findings:accept-critical`), `ci` | najmniejsze uprawnienia; „CRITICAL akceptuje tylko approver” sprawdzane przez uprawnienie                 |
| Zawsze zostaje ≥1 użytkownik z `iam:manage` (422)                                            | inaczej nikt nie mógłby już zmienić ról; zmiany IAM pod blokadą `pg_advisory_xact_lock`, test współbieżny |
| Roli `analyst` nie da się usunąć (422)                                                       | dostaje ją każdy nowy użytkownik                                                                          |
| Własny prosty mechanizm migracji zamiast biblioteki                                          | ok. 50 linii, każdy plik w transakcji i tylko raz                                                         |

## Zmiany względem pierwotnego planu (naniesione w `ignore/PROJEKT.md` i `ignore/ZAKRES_PRAC.txt`)

- Auth ma rejestrację i API do zarządzania rolami (plan zakładał tylko seed).
- Pełny RBAC zamiast tabeli `users` z rolą.
- JWT weryfikuje tylko gateway (plan: gateway i moduły).
- MCP ma przechodzić przez gateway (plan: bezpośrednio do findings).
- `ignore/ZGLOSZENIE.txt` nie wspomina o administratorze i rejestracji (zgłoszenie już wysłane, nie zmieniamy).

## Następne kroki

1. **findings** (rdzeń): agregat `Finding` z regułami przejść stanów, deduplikacja (fingerprint),
   optimistic locking (`version` + `If-Match`, test 50 równoległych PATCH), porty i adaptery.
2. **scanning**: parser Terraform (`hashicorp/hcl/v2`), 4-5 reguł, `Idempotency-Key`, outbox w transakcji.
3. **policy**: bramka PASS / FAIL / PENDING, bez bazy.
4. MCP w findings (przez gateway), testy architektoniczne (np. `depguard`), 2 ADR-y, sprawozdanie.

## Otwarte sprawy

- Link do `PROJEKT.md` w README nie działa (plik przeniesiony do `ignore/`).
