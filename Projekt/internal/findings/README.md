# findings (rdzeń)

> „Co wykryto i w jakim jest stanie?”

Prowadzi znalezisko od wykrycia, przez decyzję analityka, po naprawę. Znalezisko to trwały obiekt między
skanami, w przeciwieństwie do naruszenia, które jest wynikiem jednego skanu.

## Powiązania

| Z kim                             | Kierunek   | Jak                                        | Co                                                             |
| --------------------------------- | ---------- | ------------------------------------------ | -------------------------------------------------------------- |
| [scanning](../scanning/README.md) | → findings | REST z outboxa, `POST /internal/events`    | `ScanCompleted` po każdym pełnym skanie                        |
| klient (analityk, approver)       | → findings | REST przez [gateway](../gateway/README.md) | lista, odczyt, triage                                          |
| policy (sesja 3)                  | → findings | REST, `GET /internal/...`                  | czy skan przetworzony, liczby otwartych CRITICAL/HIGH          |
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

| Metoda i ścieżka                                                                   | Uprawnienie       | Opis                                            |
| ---------------------------------------------------------------------------------- | ----------------- | ----------------------------------------------- |
| `GET /findings?repository=&status=&severity=`                                      | `findings:read`   | lista; wygasła akceptacja liczy się jako `open` |
| `GET /findings/{id}`                                                               | `findings:read`   | jedno znalezisko, wersja w `ETag`               |
| `PATCH /findings/{id}/status` + `If-Match: "<wersja>"` `{status, reason?, until?}` | `findings:triage` | triage                                          |
| `POST /internal/events`                                                            | sieć Dockera      | przyjęcie skanu (niżej)                         |
| `GET /findings/health`                                                             | publiczne         | 200                                             |

Błędy: 400 złe dane (brak `If-Match`, brak uzasadnienia), 401, 403, 404, 409 nieaktualna wersja,
422 niedozwolone przejście (np. ręczne `resolved`, CRITICAL bez approvera).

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
400 znaczy, że zdarzenie jest złe i ponawianie nic nie da. Całe przyjęcie idzie w jednej transakcji pod blokadą
repozytorium (`pg_advisory_xact_lock`), więc dwa skany tego samego repozytorium nie tworzą duplikatów.

## Dane (schemat `findings`)

| Tabela             | Co trzyma                                                       |
| ------------------ | --------------------------------------------------------------- |
| `findings`         | znaleziska z wersją i akceptacją ryzyka                         |
| `processed_events` | przyjęte `event_id` (powtórka nic nie robi) i ich `scan_id`     |
| `repo_scan_state`  | ostatni zastosowany skan repozytorium (odrzuca spóźnione skany) |

## Kod

| Katalog                | Rola                                                             |
| ---------------------- | ---------------------------------------------------------------- |
| [domain/](domain/)     | agregat `Finding`, `Reconcile`, reguły przejść                   |
| [app/](app/)           | `IngestScan`, `ListFindings`, `Finding`, `Triage` i port `Store` |
| [postgres/](postgres/) | adapter `Store` + [migracje](postgres/migrations/)               |
| [httpapi/](httpapi/)   | adapter REST                                                     |

Start usługi: [cmd/findings](../../cmd/findings/main.go). Zmienne: `DATABASE_URL`, `HTTP_ADDR`.

## Testy

```sh
go test -race ./test/unit/findings/...           # każda reguła przejść (+ i −), Reconcile
go test -race ./test/integration/findings/...    # każdy przypadek użycia przez REST na Postgresie
```

- pytanie badawcze (50 równoległych PATCH z tą samą wersją → 1 × 200, 49 × 409):
  `go test -race -count=1 -v -run TestFiftyConcurrentTriagesSaveExactlyOne ./test/integration/findings/`
- Bruno: folder `bruno/4 Findings`
