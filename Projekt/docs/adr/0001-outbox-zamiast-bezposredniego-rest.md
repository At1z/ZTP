# ADR 0001: Outbox zamiast bezpośredniego wywołania REST ze scanning do findings

Status: przyjęta (sesja 2, 2026-12-20; limit rozmiaru zdarzenia dodany w sesji 4)

## Kontekst

Po skanie scanning musi przekazać naruszenia do findings, bo dopiero findings tworzy z nich znaleziska,
rozwiązuje naprawione i decyduje, co widzi bramka. Wymaganie 4.0: zdarzenie nie może zginąć przy awarii,
a powtórzone żądanie nie może wykonać się drugi raz.

Wywołanie REST w trakcie `POST /scans` ma dwa złe zakończenia:

- findings nie działa: albo skan zwraca błąd (CI nie może skanować, bo nie działa inny moduł), albo skan
  jest zapisany, a zdarzenie ginie. Wtedy bramka zostaje w `PENDING` na zawsze, a naprawione problemy
  nigdy nie dostają `resolved`;
- zapis skanu i wywołanie to dwie operacje bez wspólnej transakcji: proces może paść między nimi.

## Decyzja

Transakcyjny outbox w scanning i odbiorca idempotentny w findings.

1. `StartScan` zapisuje w **jednej transakcji** skan, naruszenia, klucz idempotentności i wiersz
   `scanning.outbox` ze zdarzeniem `ScanCompleted`
   ([app/service.go](../../internal/scanning/app/service.go)). Albo jest wszystko, albo nic.
2. Relay (gorutyna w procesie scanning, [app/relay.go](../../internal/scanning/app/relay.go)) co sekundę
   rezerwuje partię zdarzeń jednym poleceniem (`FOR UPDATE SKIP LOCKED` + dzierżawa 5 min,
   [postgres/store.go](../../internal/scanning/postgres/store.go)) i wysyła je **poza transakcją**
   na `POST /internal/events`. Dostarczanie jest co najmniej raz:
   - 200 oznacza dostarczone,
   - 400 oznacza odrzucone na stałe (zostaje w tabeli z `last_error`),
   - inny błąd albo brak odpowiedzi to ponowienie po 1, 2, 4… s, najwyżej co minutę.
3. Findings przyjmuje zdarzenie w jednej transakcji
   ([app/service.go](../../internal/findings/app/service.go), `IngestScan`):
   - `processed_events`: drugie dostarczenie tego samego `event_id` nic nie zmienia (`duplicate`),
   - `repo_scan_state`: starszy skan dostarczony po nowszym nie zmienia znalezisk (`superseded`),
   - blokada repozytorium (`pg_advisory_xact_lock`): dwa zdarzenia tego samego repozytorium nie tworzą duplikatów.
4. Skan, którego zdarzenie przekroczyłoby limit findings (32 MiB), jest odrzucany przed zapisem (400),
   więc każdy przyjęty skan da się dostarczyć ([app/events.go](../../internal/scanning/app/events.go)).

## Co zyskujemy

- Skan działa, gdy findings leży. Zdarzenie czeka w tabeli i dochodzi po powrocie findings.
- Brak stanu „skan jest, zdarzenia nie ma”: oba zapisy są w jednej transakcji.
- Kilka instancji relaya nie wysyła tego samego zdarzenia (`SKIP LOCKED`), a zdarzenie padniętego relaya
  wraca do kolejki po dzierżawie.
- Ponowienia są bezpieczne, bo odbiorca jest idempotentny. „Co najmniej raz” po stronie nadawcy razem
  z deduplikacją po stronie odbiorcy daje efekt „dokładnie raz”.
- Wolny findings nie trzyma połączeń ani blokad w scanning, bo wysyłka idzie poza transakcją.

## Co tracimy

- **Spójność ostateczna.** Odpowiedź 201 nie znaczy, że znaleziska już są. Bramka przez ten czas zwraca
  `PENDING`, a klient (`scripts/ci-gate.sh`) musi odpytywać z limitem czasu.
- **Zmienia się kolejność.** Ponowienie może dostarczyć starszy skan po nowszym. Dlatego potrzebne jest
  `repo_scan_state` i wynik `superseded`, a bramka dla zastąpionego skanu daje `FAIL` z prośbą o nowy skan.
- Więcej kodu: tabela, relay, dzierżawa, ponowienia, deduplikacja i ich testy.
- Zdarzenie padniętego relaya czeka do końca dzierżawy (do 5 min).
- Zdarzenie odrzucone na stałe (400) nie ma ekranu ani ręcznego ponowienia, tylko wiersz z `last_error`
  (poza zakresem). Limit rozmiaru sprawia, że poprawny skan nie trafia do tej grupy.

## Odrzucone opcje

- **REST w trakcie `POST /scans`**: znika przy awarii findings (opisane wyżej).
- **REST z ponowieniami w pamięci**: zdarzenie ginie przy restarcie scanning.
- **Broker wiadomości (RabbitMQ, Kafka)**: dodatkowa usługa w `docker compose` i dalej problem
  „zapis do bazy + publikacja do brokera” bez wspólnej transakcji, czyli i tak outbox. Przy jednym
  odbiorcy nic nie daje.
- **Findings czyta schemat `scanning`**: łamie zasadę, że moduł nie czyta cudzych schematów.
- **Relay jako osobna usługa**: więcej konfiguracji, a `SKIP LOCKED` i tak pozwala na wiele instancji scanning.
- **Chude zdarzenie (tylko `scan_id`, findings pobiera naruszenia)**: rozważone w sesji 4 przy limicie
  rozmiaru. Daje zależność findings → scanning i nowy endpoint, a limit 32 MiB wystarcza.

## Jak sprawdzone

Testy integracyjne na prawdziwym Postgresie ([test/integration/scanning](../../test/integration/scanning/),
[test/integration/findings](../../test/integration/findings/)):

| Zachowanie                                         | Test                                                       |
| -------------------------------------------------- | ---------------------------------------------------------- |
| skan, naruszenia i zdarzenie zapisują się razem    | `TestScanSavesScanAndEventTogether`                        |
| findings nie działa: zdarzenie czeka i dochodzi    | `TestEventWaitsWhileFindingsIsDownAndArrivesLater`         |
| dwa relaye nie wysyłają tego samego                | `TestTwoRelaysNeverSendTheSameEvent`                       |
| relay padł w trakcie wysyłki                       | `TestEventOfCrashedRelayIsDeliveredAfterLease`             |
| 400 nie jest ponawiane                             | `TestEventRejectedByFindingsIsNotRetried`                  |
| powtórne dostarczenie nic nie zmienia              | `TestRedeliveredEventChangesNothing`                       |
| równoległe powtórki stosują zdarzenie raz          | `TestConcurrentRedeliveriesApplyEventOnce`                 |
| zbyt duże zdarzenie odrzucone przed zapisem        | `TestScanWhoseEventFindingsCannotTakeIsRefusedAndNotSaved` |
| całość przez gateway: skan → PENDING → FAIL → PASS | `TestCIScanThenGateFailsAndPassesAfterFix`                 |
