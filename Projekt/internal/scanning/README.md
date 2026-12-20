# scanning

> „Co jest nie tak w konfiguracji repozytorium?”

Przyjmuje **wszystkie** pliki IaC repozytorium (pełny skan), czyta z nich zasoby, sprawdza je regułami
bezpieczeństwa i przekazuje wynik do [findings](../findings/README.md) jako zdarzenie `ScanCompleted`.

## Powiązania

| Z kim                             | Kierunek   | Jak                                        | Co                                                |
| --------------------------------- | ---------- | ------------------------------------------ | ------------------------------------------------- |
| klient (analityk, CI)             | → scanning | REST przez [gateway](../gateway/README.md) | `POST /scans`, `GET /scans/{id}`                  |
| [findings](../findings/README.md) | scanning → | REST z outboxa, `POST /internal/events`    | `ScanCompleted`: naruszenia jednego pełnego skanu |
| [auth](../auth/README.md)         | —          | pośrednio: tożsamość z nagłówków gatewaya  | uprawnienia `scans:create`, `scans:read`          |

**Gdy findings nie działa**, skan i tak się udaje (201): zdarzenie czeka w outboxie, a relay ponawia wysyłkę
(1 s, 2 s, 4 s… do 1 min), aż findings je przyjmie. Odpowiedź 400 oznacza zdarzenie złe na zawsze: relay
przestaje je wysyłać i zapisuje błąd w `last_error`. Findings pomija powtórzone zdarzenia, więc wysyłka
„co najmniej raz” niczego nie dubluje.

Relay **nie trzyma transakcji w trakcie wysyłki**: jednym zapytaniem rezerwuje zdarzenia (przesuwa
`next_attempt_at` o `ClaimLease` = 5 min, `FOR UPDATE SKIP LOCKED`), wysyła je poza transakcją i oznacza wynik.
Wolny findings nie blokuje więc połączeń ani wierszy, a relay, który padnie w trakcie, zostawia zdarzenia
do ponownej wysyłki po wygaśnięciu rezerwacji. Kontrakt zdarzenia opisuje [findings](../findings/README.md#przyjęcie-skanu).

## Przepływ

```
POST /scans ── ScanRequest.Validate ── Parser (terraform) ── []Resource ── Rule.Check ── Scan
                                                                                          │
              jedna transakcja: idempotency_keys + scans + violations + outbox  ◄─────────┘
                                                                                          │
Relay (co 1 s) ── claim (lease 5 min, SKIP LOCKED) ── POST findings/internal/events ── mark ◄─┘
```

## Model i reguły

| Pojęcie                              | Gdzie                                          |
| ------------------------------------ | ---------------------------------------------- |
| `Resource`, `Body`, `Block`          | [domain/resource.go](domain/resource.go)       |
| `Value` (znana albo `Unknown`)       | [domain/value.go](domain/value.go)             |
| `Rule`, `Violation`                  | [domain/rule.go](domain/rule.go)               |
| 4 reguły                             | [domain/rules.go](domain/rules.go)             |
| `ScanRequest`, `Scan`                | [domain/scan.go](domain/scan.go)               |
| `IdempotencyKey`, `Replay`           | [domain/idempotency.go](domain/idempotency.go) |
| porty `Parser`, `Store`, `Publisher` | [app/ports.go](app/ports.go)                   |

| Reguła                    | Ważność  | Wykrywa                                                                                                                                                           |
| ------------------------- | -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `S3_PUBLIC_ACL`           | CRITICAL | `acl = "public-read"` / `"public-read-write"` w `aws_s3_bucket` albo `aws_s3_bucket_acl`                                                                          |
| `SG_OPEN_TO_WORLD`        | HIGH     | ruch przychodzący z `0.0.0.0/0` / `::/0`: `ingress` w `aws_security_group`, `aws_security_group_rule` (`type = "ingress"`), `aws_vpc_security_group_ingress_rule` |
| `RDS_PUBLICLY_ACCESSIBLE` | HIGH     | `publicly_accessible = true` w `aws_db_instance` / `aws_rds_cluster_instance`                                                                                     |
| `EBS_UNENCRYPTED`         | MEDIUM   | `aws_ebs_volume` bez `encrypted = true`                                                                                                                           |

- **Wartość nieznana nie jest naruszeniem.** `var.x`, odwołania (`aws_kms_key.main.arn`) i funkcje parser
  oznacza jako `Unknown`; reguła zgłasza tylko to, co da się udowodnić. `null` znaczy „nie ustawione”.
- **Jedno naruszenie reguły na zasób**, nawet przy kilku otwartych blokach `ingress`.
- **Plik bez parsera jest odrzucany (400)**, a nie pomijany: inaczej findings uznałby jego problemy za naprawione.
- **Idempotentność:** klucz należy do użytkownika. Ta sama treść (kolejność plików bez znaczenia) zwraca
  pierwszy skan, inna treść daje 409. Równoległe powtórki czekają na unikalnym kluczu i dostają ten sam skan.
- **Skan bez naruszeń też wysyła zdarzenie**, bo tylko tak findings rozwiązuje naprawione problemy.

Nowy format IaC (np. Kubernetes YAML) to nowa implementacja `Parser`; reguły i przypadki użycia się nie zmieniają.

## API

Kontrakt: [api/scanning.yaml](../../api/scanning.yaml) (OpenAPI 3.0). Testy integracyjne sprawdzają z nim każdą odpowiedź,
a [test/unit/contract](../../test/unit/contract/routes_test.go) pilnuje, że opisuje dokładnie trasy z `router.go`.

| Metoda i ścieżka                                                           | Uprawnienie    | Odpowiedź                                                           |
| -------------------------------------------------------------------------- | -------------- | ------------------------------------------------------------------- |
| `POST /scans` + `Idempotency-Key` `{repository, files: [{path, content}]}` | `scans:create` | 201 ze skanem i `Location`; powtórka: + `Idempotent-Replayed: true` |
| `GET /scans/{id}`                                                          | `scans:read`   | 200 ze skanem                                                       |
| `GET /scans/health`                                                        | publiczne      | 200                                                                 |

Skan: `{id, repository, scanned_at, files, resources, violations: [{rule_id, severity, file, line, resource, message}]}`.

Błędy: 400 (brak klucza, zły JSON, treść ponad 1 MiB, brak plików, powtórzona ścieżka, błąd składni z plikiem i linią, nieobsługiwany
plik, id nie jest UUID), 401, 403, 404 (brak skanu), 409 (klucz użyty dla innej treści).

## Dane (schemat `scanning`)

| Tabela             | Co trzyma                                                                            |
| ------------------ | ------------------------------------------------------------------------------------ |
| `scans`            | skan: repozytorium, czas, liczba plików i zasobów                                    |
| `violations`       | naruszenia skanu w ustalonej kolejności (`position`)                                 |
| `idempotency_keys` | `(user_id, key)` → hash treści i `scan_id`                                           |
| `outbox`           | zdarzenia do wysłania: `attempts`, `next_attempt_at`, `delivered_at` / `rejected_at` |

## Kod

| Katalog                            | Rola                                               |
| ---------------------------------- | -------------------------------------------------- |
| [domain/](domain/)                 | model i reguły (bez HCL, bazy i HTTP)              |
| [app/](app/)                       | `StartScan`, `Scan`, `Relay` i porty               |
| [terraform/](terraform/)           | adapter `Parser` na `hashicorp/hcl/v2`             |
| [postgres/](postgres/)             | adapter `Store` + [migracje](postgres/migrations/) |
| [httpapi/](httpapi/)               | adapter REST                                       |
| [findingsclient/](findingsclient/) | adapter `Publisher`: wysyła zdarzenia do findings  |

Start usługi (API + relay): [cmd/scanning](../../cmd/scanning/main.go). Zmienne: `DATABASE_URL`, `FINDINGS_URL`,
`HTTP_ADDR` (domyślnie `:8080`).

## Testy

```sh
go test -race ./test/unit/scanning/...           # reguły (+ i −), parser, skan, idempotentność, relay
go test -race ./test/integration/scanning/...    # każdy przypadek użycia na Postgresie, outbox i awaria findings
```

- reguły: [rules_test.go](../../test/unit/scanning/domain/rules_test.go), parser:
  [parser_test.go](../../test/unit/scanning/terraform/parser_test.go)
- powtórki: `TestConcurrentRetriesStartOneScan`, outbox: `TestEventWaitsWhileFindingsIsDownAndArrivesLater`,
  `TestTwoRelaysNeverSendTheSameEvent`, `TestEventOfCrashedRelayIsDeliveredAfterLease` w [test/integration/scanning](../../test/integration/scanning/)
- Bruno: folder `bruno/3 Scans`
