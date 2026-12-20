# policy

> „Czy CI może iść dalej po tym skanie?”

Bramka jakości. Dla skanu zwraca werdykt `PASS`, `FAIL` (z powodami) albo `PENDING`. Nie ma własnej bazy:
o stan znalezisk pyta [findings](../findings/README.md) przy każdym żądaniu, a progi bierze z konfiguracji.

## Powiązania

| Z kim                             | Kierunek | Jak                                                                                             | Co                                                          |
| --------------------------------- | -------- | ----------------------------------------------------------------------------------------------- | ----------------------------------------------------------- |
| klient (CI, analityk)             | → policy | REST przez [gateway](../gateway/README.md)                                                      | `GET /gates/{scanId}`                                       |
| [findings](../findings/README.md) | policy → | REST, [`GET /internal/scans/{id}/summary`](../findings/README.md#podsumowanie-skanu-dla-bramki) | czy skan przetworzony, liczby znalezisk wg statusu          |
| [auth](../auth/README.md)         | —        | pośrednio: tożsamość z nagłówków gatewaya                                                       | uprawnienie `gates:read` (role `analyst`, `approver`, `ci`) |

**Gdy findings nie działa** (brak połączenia, timeout 5 s, inny kod niż 200), bramka odpowiada **503**
z ogólnym komunikatem, a szczegóły trafiają do logu. Nigdy nie zgaduje werdyktu: brak odpowiedzi to nie `PASS`.

## Reguły

| Werdykt   | Kiedy                                                                                         |
| --------- | --------------------------------------------------------------------------------------------- |
| `PENDING` | findings nie dostało jeszcze zdarzenia skanu (outbox w drodze albo nieznany `scanId`)         |
| `FAIL`    | nierozwiązanych CRITICAL > `GATE_MAX_CRITICAL` **lub** nierozwiązanych HIGH > `GATE_MAX_HIGH` |
| `PASS`    | w pozostałych przypadkach                                                                     |

- **Nierozwiązane** = `open` + `acknowledged`. `acknowledged` znaczy tylko „widzę”, problem dalej jest w kodzie.
  Przepuszcza dopiero jawna akceptacja ryzyka (`accepted_risk`, z uzasadnieniem i terminem; CRITICAL tylko approver).
- **Wygasła akceptacja** liczy się jako `open` (liczy findings, `EffectiveStatus`).
- MEDIUM i LOW nigdy nie blokują.
- Każdy przekroczony próg daje osobny powód w `reasons`.
- **Skan zastąpiony** (`superseded`) to zawsze `FAIL` z powodem „scan again” i nowszym skanem w `superseded_by`.
  Findings trzyma tylko aktualny stan repozytorium, który pochodzi już z nowszego skanu (może innego commita albo
  gałęzi), więc nic nie mówi o kodzie tego skanu. `PASS` przepuszczałby commit na podstawie cudzego skanu.
  `ci-gate.sh` robi nowy skan przy każdym uruchomieniu pipeline'u, więc ponowienie kroku wystarczy.

Reguły: [domain/gate.go](domain/gate.go) (`Thresholds.Evaluate`, `ScanState.Unresolved`).

## API

Kontrakt: [api/policy.yaml](../../api/policy.yaml) (OpenAPI 3.0). Testy integracyjne sprawdzają z nim każdą odpowiedź,
a [test/unit/contract](../../test/unit/contract/routes_test.go) pilnuje, że opisuje dokładnie trasy z `router.go`.

| Metoda i ścieżka      | Uprawnienie  | Opis                     |
| --------------------- | ------------ | ------------------------ |
| `GET /gates/{scanId}` | `gates:read` | werdykt bramki dla skanu |
| `GET /gates/health`   | publiczne    | 200                      |

```json
{
  "scan_id": "uuid",
  "verdict": "FAIL",
  "repository": "acme/infra",
  "reasons": ["1 unresolved CRITICAL finding(s) (open or acknowledged), at most 0 allowed: ..."],
  "superseded_by": "uuid (tylko gdy skan zastąpiony)",
  "unresolved": { "CRITICAL": 1, "HIGH": 0 },
  "thresholds": { "max_critical": 0, "max_high": 0 }
}
```

Werdykt to zawsze 200 (też `FAIL`): to odpowiedź na pytanie, nie błąd. `PENDING` nie ma `repository`
ani `unresolved`, skan zastąpiony nie ma `unresolved` (liczby należą do nowszego skanu). Błędy: 401, 403, 503 (findings nie odpowiada).

Użycie w pipeline: [scripts/ci-gate.sh](../../scripts/ci-gate.sh) wysyła pliki `.tf` z katalogu, odpytuje
bramkę co sekundę, aż werdykt przestanie być `PENDING`, i kończy się kodem 0 (`PASS`), 1 (`FAIL`) albo 2 (błąd).
Pomija `.terraform/` (moduły pobrane przez `terraform init` to nie kod repozytorium). Odpowiedź 502/503/504 albo brak
połączenia traktuje jak `PENDING` do `GATE_TIMEOUT` (moduł właśnie startuje), inny błąd kończy od razu.

## Konfiguracja

| Zmienna             | Domyślnie | Co                                                             |
| ------------------- | --------- | -------------------------------------------------------------- |
| `FINDINGS_URL`      | —         | adres findings w sieci Dockera                                 |
| `GATE_MAX_CRITICAL` | `0`       | ile nierozwiązanych CRITICAL przepuścić (ujemna = błąd startu) |
| `GATE_MAX_HIGH`     | `0`       | ile nierozwiązanych HIGH przepuścić                            |
| `HTTP_ADDR`         | `:8080`   | adres nasłuchu                                                 |

## Kod

| Katalog                            | Rola                                                   |
| ---------------------------------- | ------------------------------------------------------ |
| [domain/](domain/)                 | `Thresholds`, `ScanState`, `Gate`, `Evaluate`          |
| [app/](app/)                       | przypadek użycia `Gate` i port `Findings`              |
| [findingsclient/](findingsclient/) | adapter portu `Findings`: REST do findings, błąd → 503 |
| [httpapi/](httpapi/)               | adapter REST                                           |

Start usługi: [cmd/policy](../../cmd/policy/main.go).

## Testy

```sh
go test -race ./test/unit/policy/...          # każdy werdykt, progi na granicy, acknowledged/accepted_risk
go test -race ./test/integration/policy/...   # bramka na prawdziwym findings i Postgresie, findings wyłączone → 503
go test -race -run TestCIScan ./test/integration/gateway/   # scenariusz CI: skan → PENDING → FAIL → poprawka → PASS
```

- CI: zadanie `e2e` w `.github/workflows/ci-projekt.yml` stawia system w Dockerze i puszcza `ci-gate.sh`
  na [examples/insecure](../../examples/insecure) (oczekiwany `FAIL`) i [examples/secure](../../examples/secure) (`PASS`).
- Bruno: folder `bruno/6 Gates`.
