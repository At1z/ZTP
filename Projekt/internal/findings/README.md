# findings (rdzeń)

> „Co wykryto i w jakim jest stanie?”

Prowadzi znalezisko od wykrycia, przez decyzję analityka, po naprawę. Znalezisko to trwały obiekt między
skanami, w przeciwieństwie do naruszenia, które jest wynikiem jednego skanu.

## Powiązania

| Z kim                             | Kierunek   | Jak                                        | Co                                                             |
| --------------------------------- | ---------- | ------------------------------------------ | -------------------------------------------------------------- |
| [scanning](../scanning/README.md) | → findings | REST z outboxa, `POST /internal/events`    | `ScanCompleted` po każdym pełnym skanie                        |
| klient (analityk, approver)       | → findings | REST przez [gateway](../gateway/README.md) | lista, odczyt, triage                                          |
| asystent AI (klient MCP)          | → findings | MCP przez gateway, `POST /findings/mcp`    | te same przypadki użycia jako narzędzia (niżej)                |
| policy                            | → findings | REST, `GET /internal/scans/{id}/summary`   | czy skan przetworzony, liczby znalezisk wg statusu i severity  |
| [auth](../auth/README.md)         | —          | pośrednio: tożsamość z nagłówków gatewaya  | `findings:read`, `findings:triage`, `findings:accept-critical` |

`/internal/*` nie jest wystawione w gatewayu: dostęp ma tylko sieć Dockera. Findings nie pyta scanning
o nic; zdarzenie niesie wszystko, czego potrzeba.

## Cykl życia

```
              acknowledge            accept risk (reason, until)
   open ───────────────► acknowledged ─────────────────► accepted_risk
    ▲ ▲                       │                              │
    │ └───────────────────────┼────── revoke / expired ──────┘
    │                         ▼
    └──── same problem ─── resolved ◄── not in the next full scan (only the system)
          seen again
```

| Z                                       | Do              | Kto                 | Warunek                                                                          |
| --------------------------------------- | --------------- | ------------------- | -------------------------------------------------------------------------------- |
| `open`                                  | `acknowledged`  | analityk            | —                                                                                |
| `open`, `acknowledged`                  | `accepted_risk` | analityk / approver | uzasadnienie i termin w przyszłości; CRITICAL tylko z `findings:accept-critical` |
| `accepted_risk`                         | `open`          | analityk / approver | odwołanie akceptacji                                                             |
| `open`, `acknowledged`, `accepted_risk` | `resolved`      | tylko system        | brak w kolejnym pełnym skanie repozytorium                                       |
| `resolved`                              | `open`          | tylko system        | ten sam fingerprint wykryty ponownie                                             |

Każde inne przejście, w tym ręczne `resolved`, to 422.

- **Deduplikacja:** `fingerprint = sha256(rule_id, file, resource)`, unikalny w repozytorium. Ten sam problem
  w kolejnym skanie aktualizuje `last_seen`, nie tworzy nowego znaleziska.
- **Wersja** rośnie przy każdej zmianie statusu (nie przy `last_seen`). Triage wymaga `If-Match: "<wersja>"`.
- **Wygasła akceptacja** liczy się jako `open` przy odczycie, a zapisuje się przy następnej zmianie lub skanie.
- **Spóźniony starszy skan** (np. po ponowieniach outboxa) jest zapisany jako przetworzony, ale nic nie zmienia.
- Kolejność błędów triage: 400 → 409 → 422.

Reguły są metodami agregatu `Finding` ([domain/finding.go](domain/finding.go), [domain/triage.go](domain/triage.go))
i funkcją `Reconcile` ([domain/scan.go](domain/scan.go)); serwis tylko wczytuje, woła i zapisuje.

## API

Kontrakt: [api/findings.yaml](../../api/findings.yaml) (OpenAPI 3.0). Testy integracyjne sprawdzają z nim każdą odpowiedź,
a [test/unit/contract](../../test/unit/contract/routes_test.go) pilnuje, że opisuje dokładnie trasy z `router.go`.

| Metoda i ścieżka                                                                   | Uprawnienie       | Opis                                            |
| ---------------------------------------------------------------------------------- | ----------------- | ----------------------------------------------- |
| `GET /findings?repository=&status=&severity=`                                      | `findings:read`   | lista; wygasła akceptacja liczy się jako `open` |
| `GET /findings/{id}`                                                               | `findings:read`   | jedno znalezisko, wersja w `ETag`               |
| `PATCH /findings/{id}/status` + `If-Match: "<wersja>"` `{status, reason?, until?}` | `findings:triage` | triage                                          |
| `POST /internal/events`                                                            | sieć Dockera      | przyjęcie skanu (niżej)                         |
| `GET /internal/scans/{scanId}/summary`                                             | sieć Dockera      | podsumowanie skanu dla bramki (niżej)           |
| `POST /findings/mcp`                                                               | `findings:read`   | serwer MCP (niżej)                              |
| `GET /findings/health`                                                             | publiczne         | 200                                             |

Błędy: 400 złe dane (brak `If-Match`, brak uzasadnienia), 401, 403, 404, 409 nieaktualna wersja,
422 niedozwolone przejście (np. ręczne `resolved`, CRITICAL bez approvera).

### MCP

Drugi adapter obok REST ([mcpapi/](mcpapi/)): oficjalne `modelcontextprotocol/go-sdk`, transport Streamable HTTP
w trybie **bezstanowym** (bez `Mcp-Session-Id`), odpowiedzi `application/json`. Idzie przez gateway jak każda
trasa `/findings/*`, z tokenem użytkownika. Narzędzia wołają **te same metody `app.Service`** co REST, więc
reguły (przejścia, CRITICAL tylko approver, wersja) działają identycznie.

| Narzędzie        | Argumenty                                      | Odpowiednik REST              | Uprawnienie       |
| ---------------- | ---------------------------------------------- | ----------------------------- | ----------------- |
| `list_findings`  | `repository?`, `status?`, `severity?`          | `GET /findings`               | `findings:read`   |
| `get_finding`    | `id`                                           | `GET /findings/{id}`          | `findings:read`   |
| `triage_finding` | `id`, `version`, `status`, `reason?`, `until?` | `PATCH /findings/{id}/status` | `findings:triage` |

- Brak tożsamości to 401, brak `findings:read` to 403 na poziomie HTTP. Brak `findings:triage` daje błąd narzędzia.
- `version` zastępuje `If-Match`: optimistic locking jest ten sam.
- Błąd przypadku użycia to błąd narzędzia (`isError: true`) z prefiksem rodzaju zamiast kodu HTTP:
  `invalid:` (400), `not found:` (404), `conflict:` (409, pobierz znalezisko jeszcze raz), `rule violation:` (422),
  `forbidden:` (403). Nieznany błąd to `internal error` bez szczegółów.

```sh
curl -s $G/findings/mcp -H "Authorization: Bearer $TOKEN" -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_findings","arguments":{"status":"open"}}}'
```

Klient MCP (np. Claude Code): `claude mcp add --transport http iac-findings http://localhost:8080/findings/mcp
--header "Authorization: Bearer $TOKEN"` (token żyje 10 minut).

### Przyjęcie skanu

Kontrakt zdarzenia, które wysyła [scanning](../scanning/README.md):

```json
{
  "event_id": "uuid",
  "type": "ScanCompleted",
  "scan_id": "uuid",
  "repository": "acme/infra",
  "scanned_at": "2026-12-20T12:00:00Z",
  "violations": [
    {
      "rule_id": "S3_PUBLIC_ACL",
      "severity": "CRITICAL",
      "file": "main.tf",
      "resource": "aws_s3_bucket.logs",
      "message": "..."
    }
  ]
}
```

Odpowiedź 200 `{"outcome": "applied" | "duplicate" | "superseded"}`: każde 200 znaczy „przyjęte, nie ponawiaj”.
400 znaczy, że zdarzenie jest złe i ponawianie nic nie da. Zdarzenie może mieć do 32 MiB (`MaxEventBytes`), więcej
niż żądanie skanu (1 MiB), bo każde naruszenie powtarza ścieżkę pliku i komunikat; scanning odrzuca skan, którego
zdarzenie by się nie zmieściło. Całe przyjęcie idzie w jednej transakcji pod blokadą
repozytorium (`pg_advisory_xact_lock`), więc dwa skany tego samego repozytorium nie tworzą duplikatów.

### Podsumowanie skanu dla bramki

Kontrakt dla [policy](../policy/README.md). Zawsze 200 (bez 404): skan, którego zdarzenia jeszcze nie ma,
może wciąż iść przez outbox, więc dostaje `processed: false` i bez `counts`.

```json
{
  "scan_id": "uuid",
  "processed": true,
  "repository": "acme/infra",
  "latest_scan_id": "uuid",
  "superseded": false,
  "counts": {
    "open": { "CRITICAL": 1, "HIGH": 0, "MEDIUM": 2, "LOW": 0 },
    "acknowledged": { "CRITICAL": 0, "HIGH": 1, "MEDIUM": 0, "LOW": 0 },
    "accepted_risk": { "CRITICAL": 0, "HIGH": 0, "MEDIUM": 0, "LOW": 0 },
    "resolved": { "CRITICAL": 0, "HIGH": 3, "MEDIUM": 0, "LOW": 0 }
  }
}
```

- `counts` to **aktualny** stan znalezisk repozytorium, ze statusem efektywnym (wygasła akceptacja = `open`).
  Findings nie trzyma stanu z chwili każdego skanu.
- `superseded: true`, gdy znaleziska odzwierciedlają nowszy skan (`latest_scan_id`): spóźniony starszy skan
  albo skan, po którym przyszedł kolejny. Które statusy blokują bramkę i co z zastąpionym skanem, decyduje policy.
- Znaleziska czytane są przed stanem repozytorium, a skan zapisuje oba w jednej transakcji, więc
  `superseded: false` gwarantuje, że `counts` pochodzą dokładnie z tego skanu (`app.Service.ScanSummary`).

## Dane (schemat `findings`)

| Tabela             | Co trzyma                                                       |
| ------------------ | --------------------------------------------------------------- |
| `findings`         | znaleziska z wersją i akceptacją ryzyka                         |
| `processed_events` | przyjęte `event_id` (powtórka nic nie robi) i ich `scan_id`     |
| `repo_scan_state`  | ostatni zastosowany skan repozytorium (odrzuca spóźnione skany) |

## Kod

| Katalog                | Rola                                                                            |
| ---------------------- | ------------------------------------------------------------------------------- |
| [domain/](domain/)     | agregat `Finding`, `Reconcile`, `Summarize`, reguły przejść                     |
| [app/](app/)           | `IngestScan`, `ListFindings`, `Finding`, `Triage`, `ScanSummary` i port `Store` |
| [postgres/](postgres/) | adapter `Store` + [migracje](postgres/migrations/)                              |
| [httpapi/](httpapi/)   | adapter REST                                                                    |
| [mcpapi/](mcpapi/)     | adapter MCP: narzędzia na tych samych przypadkach użycia                        |

Start usługi: [cmd/findings](../../cmd/findings/main.go). Zmienne: `DATABASE_URL`, `HTTP_ADDR`.

## Testy

```sh
go test -race ./test/unit/findings/...           # każda reguła przejść (+ i −), Reconcile
go test -race ./test/integration/findings/...    # każdy przypadek użycia przez REST na Postgresie
```

- pytanie badawcze (50 równoległych PATCH z tą samą wersją → 1 × 200, 49 × 409):
  `go test -race -count=1 -v -run TestFiftyConcurrentTriagesSaveExactlyOne ./test/integration/findings/`
- MCP przez prawdziwego klienta SDK ([test/integration/mcptest](../../test/integration/mcptest/mcptest.go)):
  `go test -race -run MCP ./test/integration/findings/ ./test/integration/gateway/`
- Bruno: folder `bruno/4 Findings`, MCP: `bruno/7 MCP`
