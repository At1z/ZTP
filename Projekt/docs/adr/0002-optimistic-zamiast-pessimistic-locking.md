# ADR 0002: Optimistic zamiast pessimistic locking przy triage znalezisk

Status: przyjęta (sesja 1, 2026-12-16; poprawka `last_seen` w sesji 4)

## Kontekst

Kilku analityków (i agent AI przez MCP) może jednocześnie zmieniać status tego samego znaleziska.
Analityk ogląda znalezisko (`GET`), myśli, a potem wysyła decyzję (`PATCH`). Między tymi żądaniami ktoś
inny mógł znalezisko potwierdzić albo zaakceptować ryzyko. Wtedy decyzja opiera się na stanie, którego już nie ma,
i nie może po cichu nadpisać cudzej zmiany (lost update). Reguła biznesowa 6 ze zgłoszenia: zmiana oparta
na nieaktualnej wersji jest odrzucana. Wymaganie 4.0: ochrona przed równoległymi zmianami, sprawdzona testem.

Ważne: konflikt dotyczy **czasu myślenia człowieka** (sekundy, minuty), a nie jednej transakcji w bazie.

## Decyzja

Optimistic locking z wersją widoczną w API.

- Znalezisko ma `version` ([domain/finding.go](../../internal/findings/domain/finding.go)), zwracaną w treści
  i w nagłówku `ETag`. Rośnie o 1 przy każdej zapisanej zmianie statusu, ręcznej i systemowej.
- `PATCH /findings/{id}/status` wymaga `If-Match: "<wersja>"`; w MCP jest to argument `version` narzędzia
  `triage_finding`.
- Domena sprawdza wersję przed regułami (`Finding.Triage` → `CheckVersion`,
  [domain/triage.go](../../internal/findings/domain/triage.go)), w kolejności 400 → 409 → 422: najpierw złe dane,
  potem nieaktualna wersja. Reguł nie sprawdzamy na stanie, którego klient nie widział.
- Zapis jest warunkowy: `UPDATE ... WHERE id = $id AND version = $wczytana`
  ([postgres/store.go](../../internal/findings/postgres/store.go), `UpdateFinding`). 0 zmienionych wierszy
  daje 409. Rozstrzyga baza, bez blokad między żądaniami.
- `last_seen` zmienia się przy każdym skanie **bez** podbijania wersji (kolejny skan z tym samym problemem nie
  unieważnia wersji, którą analityk ogląda) i dlatego nigdy się nie cofa (`GREATEST(last_seen, $nowy)`).

## Co zyskujemy

- Wykrywamy nieaktualny widok człowieka, czego blokada w bazie nie potrafi: między `GET` a `PATCH` nie ma
  otwartej transakcji.
- Brak blokad trzymanych między żądaniami, więc nie ma zakleszczeń, wiszących blokad po zamkniętej karcie
  ani limitów czasu blokady.
- Bezstanowe API: wersja jedzie w żądaniu, więc działa tak samo przez REST, MCP i gateway.
- Klient dostaje jasny sygnał: 409 znaczy „pobierz znalezisko jeszcze raz i zdecyduj ponownie”.

## Co tracimy

- Przegrany w wyścigu musi ponowić pracę (pobrać znalezisko i zdecydować jeszcze raz). Przy dużej liczbie
  konfliktów to byłoby uciążliwe. Tutaj konflikty są rzadkie (zwykle jeden analityk na znalezisko).
- Klient musi przechowywać i odsyłać wersję (`If-Match`), więc API jest trochę trudniejsze w użyciu.
- Pola zmieniane bez wersji wymagają osobnej reguły zapisu. Przegląd w sesji 4 znalazł, że triage mógł
  nadpisać `last_seen` zapisany przez skan. Poprawka: `GREATEST` i test
  `TestTriageDoesNotMoveLastSeenBack` ([test/integration/findings/postgres](../../test/integration/findings/postgres/store_test.go)).

## Odrzucone opcje

- **Pessimistic locking (`SELECT ... FOR UPDATE`) przy triage**: blokada żyje tylko w transakcji, a ta trwa
  jedno żądanie. Dwa `PATCH` po sobie zostałyby po prostu wykonane kolejno: drugi nadpisałby pierwszy,
  bo nie wie, co widział jego autor. Blokada na czas myślenia (check-out znaleziska) wymagałaby tabeli blokad,
  wygasania i odblokowania. To dużo kodu, a blokada zostaje, gdy ktoś zamknie kartę.
- **Ostatni zapis wygrywa**: łamie regułę 6 ze zgłoszenia.
- **Porównywanie znaczników czasu zamiast wersji**: rozdzielczość zegara i rozjechane zegary; liczba
  jest prostsza i jednoznaczna.

## Gdzie zostaje pessimistic locking

Tam, gdzie konflikt jest w obrębie jednej transakcji, a nie czasu myślenia człowieka, używamy blokad:

- przyjęcie skanu: `pg_advisory_xact_lock(repozytorium)` + `FOR UPDATE` na znaleziskach. Dwa skany tego samego
  repozytorium nie mogą równolegle tworzyć tych samych znalezisk. Triage w trakcie skanu dostaje 409,
  bo skan podbija wersję przy zmianie statusu;
- zmiany IAM w auth: `pg_advisory_xact_lock`, żeby dwa równoległe odebrania nie zostawiły systemu
  bez administratora (`TestConcurrentRemovalsKeepOneAdministrator`).

## Jak sprawdzone

Pytanie badawcze: ile z 50 jednoczesnych zmian statusu tego samego znaleziska system zapisze?

`TestFiftyConcurrentTriagesSaveExactlyOne`
([test/integration/findings/api_test.go](../../test/integration/findings/api_test.go)): 50 gorutyn startuje
naraz (wspólny kanał `start`) i wysyła `PATCH` z `If-Match: "1"`. Połowa żąda `acknowledged`, połowa
`accepted_risk` z uzasadnieniem, każda jako inny użytkownik, na prawdziwym Postgresie.

Wynik: **1 × 200, 49 × 409** w każdym z 40 uruchomień (2 × `go test -race -count=20`, 2026-12-20). W bazie zostaje wersja 2 i jedna spójna
zmiana: status `accepted_risk` zawsze idzie razem z danymi akceptacji, a `acknowledged` bez nich.

Pozostałe testy: `TestTriageErrorKinds` (kolejność 400 → 409 → 422), `TestMCPTriageWithStaleVersionIsConflict`
(to samo przez MCP), testy jednostkowe `CheckVersion` w [test/unit/findings/domain](../../test/unit/findings/domain/).
