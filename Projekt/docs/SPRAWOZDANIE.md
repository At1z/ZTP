# Sprawozdanie: skaner bezpieczeństwa IaC

Deklarowana ocena: **4.0**. Kod: [Projekt/](../), uruchomienie `make up`, testy `make test`.
Linki prowadzą do kodu i testów; szczegóły modułów są w ich `README.md`.

## 1. Problem i wzorzec analityczny

Błędy w konfiguracji chmury opisanej kodem (publiczny kubełek S3, baza z publicznym IP, port SSH otwarty
na internet) to częsta przyczyna wycieków. Sam skaner, który wypisuje listę błędów, nie wystarcza zespołowi.
Ten sam problem pojawia się w każdym skanie, ktoś musi zdecydować, czy go naprawić, czy świadomie zaakceptować,
a pipeline potrzebuje odpowiedzi „czy tę wersję można wdrożyć”.

Sednem systemu jest więc **zarządzanie znaleziskami**, a skaner jest świadomie prosty. Wzorzec analityczny to
**obserwacja i trwały obiekt ze stanem**:

- **Naruszenie** (`Violation`) to jednorazowa obserwacja jednego skanu: reguła, plik, linia, zasób. Nie zmienia
  się i nie ma tożsamości poza skanem.
- **Znalezisko** (`Finding`) to trwały obiekt między skanami. Tożsamość to odcisk
  `sha256(reguła, plik, zasób)` w obrębie repozytorium. Status zmieniają dwa źródła: decyzje ludzi (triage)
  i kolejne obserwacje (skan). Naruszenia nie ma w kolejnym pełnym skanie, więc znalezisko jest `resolved`.
  Wraca, więc znalezisko znów jest `open`.
- **Werdykt** (`Gate`) to odczyt: stan znalezisk repozytorium porównany z progami polityki.

Z tego podziału wynika podział na moduły (rozdz. 2): skanowanie produkuje obserwacje, znaleziska prowadzą
cykl życia, polityka tylko czyta i ocenia.

## 2. Moduły i architektura

| Moduł      | Pytanie                                  | Architektura wnętrza                                                                        | Dane               |
| ---------- | ---------------------------------------- | ------------------------------------------------------------------------------------------- | ------------------ |
| `gateway`  | którędy wchodzi żądanie, czy je wpuścić  | reverse proxy + weryfikacja JWT, bez domeny                                                 | brak               |
| `auth`     | kim jest użytkownik, co mu wolno         | warstwy `domain` / `app` (port `Store`) / adaptery                                          | schemat `auth`     |
| `scanning` | co jest nie tak w konfiguracji           | potok parser → reguły → skan; porty `Parser`, `Store`, `Publisher`                          | schemat `scanning` |
| `findings` | co wykryto i w jakim jest stanie (rdzeń) | porty i adaptery, **dwa adaptery wejściowe** (REST i MCP) na tych samych przypadkach użycia | schemat `findings` |
| `policy`   | czy wersję można wdrożyć                 | domena + port `Findings` + adapter REST, **bez bazy**                                       | brak (progi z env) |

Architektura jest dobrana do modułu, a nie jednakowa:

- **findings** ma najwięcej reguł i dwa wejścia, więc domena jest niezależna od wszystkiego. Agregat `Finding`
  i funkcja `Reconcile` ([domain/](../internal/findings/domain/)) nie importują bazy ani HTTP. Przypadki
  użycia w [app/service.go](../internal/findings/app/service.go) wczytują obiekt, wołają jego metodę i zapisują
  wynik przez port `Store`. REST ([httpapi/](../internal/findings/httpapi/)) i MCP
  ([mcpapi/](../internal/findings/mcpapi/)) wołają te same metody `app.Service`, więc reguły działają
  identycznie w obu protokołach.
- **scanning** to potok bez cyklu życia. Wspólny model `Resource` / `Body` / `Value` nie zależy od formatu
  pliku, a wartość jest znana albo `Unknown` (zmienna, odwołanie, funkcja). Parser Terraform to adapter portu
  `Parser`, więc nowy format (np. Kubernetes YAML) to nowa implementacja, bez zmian w regułach (OCP).
  20 reguł ([domain/rules\_\*.go](../internal/scanning/domain/)) implementuje interfejs `Rule` i zgłasza tylko to,
  co da się udowodnić z pliku.
- **policy** nie ma własnego stanu: wszystko, czego potrzebuje, wie findings. Baza oznaczałaby kopię znalezisk
  i problem ich synchronizacji. Reguła bramki (`Thresholds.Evaluate`,
  [domain/gate.go](../internal/policy/domain/gate.go)) jest w domenie policy, a findings zwraca tylko liczby
  znalezisk według statusu i severity. Findings nie zna pojęcia bramki.
- **auth** i **gateway** to infrastruktura. Tylko gateway weryfikuje JWT. Usuwa nagłówki `X-User-*` przysłane
  przez klienta i wstawia własne. Moduły czytają tożsamość przez `platform/identity` i sprawdzają
  **uprawnienie**, nigdy nazwę roli.

Granice pilnuje automat: **testy architektoniczne** to reguły `depguard` w [.golangci.yml](../.golangci.yml),
uruchamiane w `make lint`, pre-commit i CI. Reguły sprawdzają, że:

- domena nie importuje `net/http`, `pgx`, `chi` ani adapterów,
- `app` nie importuje adapterów,
- żaden moduł nie importuje innego modułu,
- `platform` i `gateway` nie znają modułów.

Działanie sprawdziłem celowo złym importem, który lint odrzucił.

### Komunikacja

| Od → do             | Protokół                                    | Co                                               | Gdy odbiorca nie działa                                 |
| ------------------- | ------------------------------------------- | ------------------------------------------------ | ------------------------------------------------------- |
| klient → gateway    | REST + JWT                                  | wszystkie operacje                               | gateway: 502                                            |
| agent AI → gateway  | **MCP** (Streamable HTTP) + JWT             | `list_findings`, `get_finding`, `triage_finding` | jak wyżej                                               |
| scanning → findings | REST z **outboxa**, `POST /internal/events` | zdarzenie `ScanCompleted` z naruszeniami         | zdarzenie czeka w outboxie, dochodzi później (ADR 0001) |
| policy → findings   | REST, `GET /internal/scans/{id}/summary`    | czy skan przetworzony, liczby znalezisk          | bramka: 503, nigdy zgadnięty werdykt                    |

`/internal/*` nie jest wystawione w gatewayu (test `TestGatewayDoesNotExposeInternalModuleRoutes`), a tylko
gateway ma port poza siecią Dockera.

### Kontrakty

Każdy moduł ma kontrakt OpenAPI w [api/](../api/) (`auth`, `scanning`, `findings`, `policy`, wspólne `common`).
Kontrakt jest pisany ręcznie i pilnowany na dwa sposoby:

1. każda odpowiedź w testach integracyjnych przechodzi walidację z kontraktem (`apitest.UseContract`,
   kin-openapi), więc istniejące testy przypadków użycia są jednocześnie testami kontraktu, a schematy
   bez nieznanych pól łapią każde dodane pole;
2. [test/unit/contract](../test/unit/contract/) porównuje ścieżki i metody kontraktu z trasami routerów.
   Test złapał `/findings/mcp` wystawione dla wszystkich metod zamiast tylko `POST`.

Kontrakt wywołania między modułami opisuje moduł, który je udostępnia: zdarzenie `ScanCompleted` i podsumowanie
skanu są w `api/findings.yaml`.

## 3. Reguły: miejsce w kodzie i test

Reguły są metodami modelu, a nie kodem w serwisie. Rodzaje błędów tworzy
[platform/apperr](../internal/platform/apperr/apperr.go), a mapuje je na kody HTTP jedno miejsce
([platform/httpjson](../internal/platform/httpjson/httpjson.go)):

- 400 złe dane,
- 409 konflikt stanu,
- 422 naruszona reguła,
- 401 / 403 / 404,
- 503 niedostępny moduł.

| # (zgłoszenie) | Reguła                                                                                                           | Kod                                                                                                                                                                          | Testy (unit + / −, integracyjne)                                                                                                                                         |
| -------------- | ---------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 1              | dozwolone przejścia; `resolved` tylko przez skan (ręcznie = 422)                                                 | `Finding.Acknowledge`, `AcceptRisk`, `RevokeAcceptance`, `Triage` ([finding.go](../internal/findings/domain/finding.go), [triage.go](../internal/findings/domain/triage.go)) | `TestTriageAppliesAllowedTransitions`, `TestTriageRejectsForbiddenTransitions`, `TestTriageCannotResolveFinding`                                                         |
| 1              | brak w pełnym skanie → `resolved`, powrót → `open`                                                               | `Reconcile` ([scan.go](../internal/findings/domain/scan.go)), `MarkResolved`, `MarkSeen`                                                                                     | `TestReconcileResolvesFindingMissingFromScan`, `TestReconcileReopensResolvedFindingFoundAgain`, `TestFixedProblemIsResolvedByNextScan`                                   |
| 2              | akceptacja z uzasadnieniem i terminem w przyszłości; po terminie liczy się jako `open`                           | `AcceptRisk`, `EffectiveStatus` (leniwie, bez schedulera)                                                                                                                    | `TestRiskAcceptanceRequiresReasonAndExpiry`, `TestRiskAcceptanceMustExpireInFuture`, `TestExpiredRiskAcceptanceCountsAsOpen`                                             |
| 3              | CRITICAL akceptuje tylko posiadacz `findings:accept-critical` (rola `approver`)                                  | `AcceptRisk` → `ErrCriticalNeedsApprover`                                                                                                                                    | `TestCriticalRiskCanBeAcceptedOnlyByApprover`, `TestTriageOfCriticalNeedsApprover` (REST i MCP)                                                                          |
| 4              | jedno naruszenie = jedno znalezisko (odcisk w repozytorium)                                                      | `Fingerprint`, `Reconcile`                                                                                                                                                   | `TestFingerprintIsStableAndDistinguishesProblems`, `TestReconcileDeduplicatesKnownProblem`                                                                               |
| 5              | bramka: nierozwiązane (`open` + `acknowledged`) CRITICAL / HIGH ponad próg = `FAIL`, nieprzetworzony = `PENDING` | `Thresholds.Evaluate`, `ScanState.Unresolved` ([gate.go](../internal/policy/domain/gate.go))                                                                                 | `TestScanNotReceivedYetIsPending`, `TestOpenCriticalFails`, `TestAcknowledgedFindingStillBlocks`, `TestAcceptedRiskDoesNotBlock`, `TestThresholdLetsThroughUpToItsLimit` |
| 6              | nieaktualna wersja = 409 (przed regułami: 400 → 409 → 422)                                                       | `CheckVersion`, `Triage`, `UpdateFinding ... WHERE version`                                                                                                                  | `TestTriageReportsErrorsInOrderInputVersionRule`, `TestTriageErrorKinds`, `TestFiftyConcurrentTriagesSaveExactlyOne`                                                     |
| 6              | powtórzone zlecenie skanu z tym samym kluczem zwraca pierwszy skan, z inną treścią = 409                         | `IdempotencyKey`, `Replay` ([idempotency.go](../internal/scanning/domain/idempotency.go))                                                                                    | `TestRetriedScanWithSameKeyReturnsFirstScan`, `TestSameKeyWithOtherFilesIsConflict`, `TestConcurrentRetriesStartOneScan`                                                 |
| —              | 20 reguł skanera; wartość `Unknown` nigdy nie jest naruszeniem                                                   | [rules\_\*.go](../internal/scanning/domain/)                                                                                                                                 | po teście + i − na regułę w [test/unit/scanning/domain](../test/unit/scanning/domain/), `TestScanOfCatalogExampleReportsEveryRuleOnce`                                   |
| —              | zawsze zostaje ≥ 1 użytkownik z `iam:manage`                                                                     | [auth/domain](../internal/auth/domain/domain.go)                                                                                                                             | `TestLastAdministratorCannotLoseIAMPermission`, `TestConcurrentRemovalsKeepOneAdministrator`                                                                             |

Liczby: 178 funkcji testów jednostkowych i 106 integracyjnych, wiele z podtestami. Testy leżą poza kodem
([test/unit](../test/unit/), [test/integration](../test/integration/)) i używają tylko publicznego API pakietów.
Integracyjne stawiają prawdziwy PostgreSQL (testcontainers), każdy test na własnej bazie, wszystkie z `-race`.

## 4. Spełnienie wymagań

| Wymaganie                                                     | Jak i gdzie                                                                                                                                                                                      |
| ------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **3.0** moduł z bazą i REST                                   | findings (i auth, scanning): schemat w Postgresie, REST przez gateway                                                                                                                            |
| **3.0** reguły w modelu domenowym                             | rozdz. 3: metody `Finding`, `Reconcile`, `Thresholds.Evaluate`, reguły skanera                                                                                                                   |
| **3.0** test + i − każdej reguły                              | rozdz. 3; każda z 20 reguł skanera ma oba przypadki                                                                                                                                              |
| **3.5** dwa moduły przez REST                                 | scanning → findings (`/internal/events`), policy → findings (`/internal/scans/{id}/summary`)                                                                                                     |
| **3.5** kontrakt modułu                                       | OpenAPI w [api/](../api/), walidacja każdej odpowiedzi w testach, test zgodności tras                                                                                                            |
| **3.5** rodzaje błędów                                        | `apperr` + `httpjson`; w triage wszystkie trzy (`TestTriageErrorKinds`), w MCP jako błąd narzędzia z prefiksem (`conflict:`, `rule violation:`)                                                  |
| **3.5** test integracyjny każdego przypadku użycia            | [test/integration](../test/integration/) dla każdego modułu i end-to-end przez gateway                                                                                                           |
| **3.5** architektura dobrana do modułu                        | rozdz. 2                                                                                                                                                                                         |
| **3.5** ciągłość pracy z AI                                   | [CLAUDE.md](../CLAUDE.md) (konwencje, wczytywany automatycznie) importuje [docs/STATUS.md](STATUS.md) (stan, decyzje z uzasadnieniem, plan; aktualizowany po każdej sesji)                       |
| **4.0** trzy moduły                                           | scanning, findings, policy (+ auth, gateway)                                                                                                                                                     |
| **4.0** dwa protokoły, w tym MCP                              | REST + serwer MCP w findings (oficjalne Go SDK, bezstanowy, przez gateway z JWT); testy prawdziwym klientem SDK, także przez gateway (`TestAssistantTriagesScannedFindingOverMCPThroughGateway`) |
| **4.0** architektura bardziej złożona niż warstwy             | porty i adaptery w findings z dwoma adapterami wejściowymi; porty w scanning i policy                                                                                                            |
| **4.0** ochrona przed równoległymi zmianami                   | optimistic locking (ADR 0002), test 50 równoległych żądań (rozdz. 6)                                                                                                                             |
| **4.0** zdarzenia nie giną, powtórka nie wykona się drugi raz | transakcyjny outbox (ADR 0001); `Idempotency-Key` w scanning; `processed_events` w findings                                                                                                      |
| **4.0** dwa ADR                                               | [ADR 0001](adr/0001-outbox-zamiast-bezposredniego-rest.md), [ADR 0002](adr/0002-optimistic-zamiast-pessimistic-locking.md), streszczenie w rozdz. 5                                              |
| **4.0** testy architektoniczne                                | `depguard` (rozdz. 2)                                                                                                                                                                            |

Poza wymaganiami: start jednym poleceniem (`make up`), CI w GitHub Actions (lint, unit, integration, build obrazów
i scenariusz e2e: [scripts/ci-gate.sh](../scripts/ci-gate.sh) na `examples/insecure` daje `FAIL`, a na
`examples/secure` daje `PASS`), kolekcja Bruno przechodząca cały scenariusz (57 żądań, 77 testów),
golangci-lint, Prettier, pre-commit.

## 5. Decyzje architektoniczne (ADR)

**[ADR 0001](adr/0001-outbox-zamiast-bezposredniego-rest.md): outbox zamiast bezpośredniego REST.** Skan,
naruszenia, klucz idempotentności i zdarzenie zapisują się w jednej transakcji. Relay w procesie scanning
wysyła zdarzenia co najmniej raz (`SKIP LOCKED`, dzierżawa 5 min, ponowienia do minuty), a findings jest
idempotentny (`processed_events`, `superseded`).

- **Zyskujemy:** skan działa, gdy findings leży, i nic nie ginie przy awarii żadnej strony.
- **Tracimy:** spójność natychmiastową. Bramka jest `PENDING`, dopóki zdarzenie idzie, kolejność dostarczenia
  może się zmienić (stąd `superseded`), a kodu i testów jest więcej.

**[ADR 0002](adr/0002-optimistic-zamiast-pessimistic-locking.md): optimistic zamiast pessimistic locking.**
Konflikt dotyczy czasu myślenia analityka między `GET` a `PATCH`, a nie jednej transakcji. Blokada w bazie
by go nie wykryła: dwa `PATCH` wykonałyby się po kolei, a drugi nadpisałby pierwszy. Wersja w `If-Match`
i warunkowy `UPDATE ... WHERE version` to wykrywają.

- **Zyskujemy:** brak blokad między żądaniami i to samo zachowanie w REST i MCP.
- **Tracimy:** przegrany ponawia pracę, a pola zmieniane bez wersji (`last_seen`) wymagają osobnej reguły zapisu.
  Pessimistic locking zostaje tam, gdzie konflikt mieści się w transakcji: przyjęcie skanu (blokada
  repozytorium) i zmiany IAM.

## 6. Pytanie badawcze

> Ile z 50 jednoczesnych zmian statusu tego samego znaleziska system zapisze, a ile odrzuci jako konflikt?

**Pomiar** (`TestFiftyConcurrentTriagesSaveExactlyOne`,
[test/integration/findings/api_test.go](../test/integration/findings/api_test.go)):

1. Jedno znalezisko w wersji 1.
2. 50 gorutyn czeka na wspólnym kanale i startuje naraz.
3. Każda jako inny użytkownik wysyła `PATCH /findings/{id}/status` z `If-Match: "1"`. Połowa żąda
   `acknowledged`, połowa `accepted_risk` z uzasadnieniem i terminem.
4. Baza to prawdziwy PostgreSQL, a pomiar idzie przez pełny stos HTTP → przypadek użycia → domena → SQL.

**Wynik:** w każdym z 40 uruchomień (`go test -race -count=20`, dwukrotnie) **1 × 200 i 49 × 409**.
Zgodnie z przewidywaniem ze zgłoszenia. W bazie zostaje wersja 2 i jedna spójna zmiana: `accepted_risk` zawsze
ma komplet danych akceptacji, a `acknowledged` nie ma ich wcale. Nie ma mieszanki dwóch zapisów.

**Dlaczego tak jest:** wszystkie 50 żądań przechodzi walidację i sprawdzenie wersji w domenie, bo każde wczytało
wersję 1. Rozstrzyga dopiero warunkowy `UPDATE ... WHERE id = $1 AND version = 1`. PostgreSQL wykonuje
konkurujące aktualizacje tego samego wiersza po kolei. Pierwsza zmienia wersję na 2, a każda następna po
odblokowaniu wiersza ponownie sprawdza warunek, nie trafia w żaden wiersz i dostaje 0 zmienionych
wierszy, czyli 409. Ochrona nie zależy od kodu aplikacji ani liczby instancji, tylko od atomowości jednego
polecenia SQL.

**Wniosek:** optimistic locking z wersją wystarcza przy wielu instancjach modułu i nie wymaga żadnych blokad
między żądaniami. Koszt ponosi 49 przegranych, którzy muszą odświeżyć znalezisko. Przy triage, gdzie konflikty
są rzadkie, to akceptowalne.

## 7. Zmiany względem zgłoszenia

- **Autoryzacja jest pełniejsza niż w zgłoszeniu:** rejestracja, logowanie, RBAC (role grupują uprawnienia,
  kod sprawdza uprawnienie) i API do zarządzania rolami. Zgłoszenie wymieniało aktorów, ale nie sposób
  ich rozróżnienia.
- **Rejestracja daje tylko odczyt** (rola `viewer`). Przegląd kodu pokazał, że konto z prawem do skanu mogło
  wysłać pusty skan dowolnego repozytorium i „rozwiązać” wszystkie jego znaleziska. Prawo do skanu i triage
  nadaje administrator ([scripts/create-user.sh](../scripts/create-user.sh)).
- **JWT weryfikuje tylko gateway**, a moduły czytają tożsamość z nagłówków. **MCP idzie przez gateway**
  z tym samym tokenem, a nie bezpośrednio do findings.
- **Bramka:** `acknowledged` też blokuje (to tylko „widzę”), a przepuszcza wyłącznie jawna akceptacja ryzyka.
  Skan zastąpiony nowszym dostaje `FAIL` z prośbą o nowy skan, bo stan repozytorium pochodzi z innego commita.
- **Skaner:** 20 reguł AWS w sześciu obszarach (zgłoszenie podawało przykłady). Każda sprawdza jeden zasób.
  Zależności między zasobami, zmienne i moduły Terraform są poza zakresem; ich wartości są `Unknown` i nie dają
  fałszywych alarmów.
- **Limity rozmiaru:** żądanie skanu do 1 MiB, zdarzenie do 32 MiB. Skan, którego zdarzenia nie da się
  dostarczyć, jest odrzucany od razu.

Pełna lista świadomych pominięć jest w [ignore/POZA_ZAKRESEM.txt](../ignore/POZA_ZAKRESEM.txt).

## Diagramy (poza limitem stron)

### C4, poziom 1: kontekst

```mermaid
flowchart LR
  analyst["Analityk / zatwierdzający<br/>(człowiek)"]
  ci["Pipeline CI<br/>(GitHub Actions, ci-gate.sh)"]
  ai["Agent AI<br/>(klient MCP)"]
  admin["Administrator<br/>(człowiek)"]
  sys(["Skaner bezpieczeństwa IaC<br/>skany Terraform, znaleziska, bramka"])
  repo[("Repozytorium<br/>z plikami .tf")]

  analyst -- "triage znalezisk (REST)" --> sys
  ai -- "te same operacje (MCP)" --> sys
  ci -- "skan + werdykt bramki (REST)" --> sys
  admin -- "role i uprawnienia (REST)" --> sys
  ci -- "czyta pliki .tf" --> repo
```

### C4, poziom 2: kontenery

```mermaid
flowchart TB
  client["Klienci: analityk, CI, agent AI"]
  subgraph docker["docker compose (sieć wewnętrzna)"]
    gw["gateway<br/>Go: reverse proxy, weryfikacja JWT"]
    auth["auth<br/>Go: rejestracja, logowanie, RBAC"]
    scan["scanning<br/>Go: parser HCL, 20 reguł, outbox + relay"]
    find["findings<br/>Go: cykl życia znalezisk, REST + MCP"]
    pol["policy<br/>Go: bramka jakości, bez bazy"]
    db[("PostgreSQL<br/>schematy auth, scanning, findings")]
  end

  client -- "HTTP: REST + MCP, JWT<br/>127.0.0.1:8080" --> gw
  gw -- "/auth" --> auth
  gw -- "/scans" --> scan
  gw -- "/findings, /findings/mcp" --> find
  gw -- "/gates" --> pol
  scan -- "POST /internal/events<br/>(outbox, co najmniej raz)" --> find
  pol -- "GET /internal/scans/{id}/summary" --> find
  auth --> db
  scan --> db
  find --> db
```

### C4, poziom 3: komponenty findings

```mermaid
flowchart TB
  subgraph in["Adaptery wejściowe"]
    rest["httpapi<br/>REST: /findings, /internal/events,<br/>/internal/scans/{id}/summary"]
    mcp["mcpapi<br/>MCP: list_findings, get_finding,<br/>triage_finding"]
  end
  subgraph core["Rdzeń (bez HTTP i bazy)"]
    svc["app.Service<br/>IngestScan, Triage, ListFindings,<br/>Finding, ScanSummary"]
    dom["domain<br/>Finding (przejścia, wersja, akceptacja),<br/>Reconcile, Fingerprint, Summarize"]
    port["port Store<br/>(interfejs)"]
  end
  pg["postgres<br/>Store: UpdateFinding WHERE version,<br/>advisory lock, processed_events"]
  db[("schemat findings")]

  rest --> svc
  mcp --> svc
  svc --> dom
  svc --> port
  pg -. "implementuje" .-> port
  pg --> db
```

### Przepływ: skan → znaleziska → bramka

```mermaid
sequenceDiagram
  participant CI as CI (ci-gate.sh)
  participant S as scanning
  participant F as findings
  participant P as policy
  CI->>S: POST /scans + Idempotency-Key
  S->>S: parse, reguły, jedna transakcja: skan + naruszenia + klucz + outbox
  S-->>CI: 201 {id}
  CI->>P: GET /gates/{id}
  P->>F: GET /internal/scans/{id}/summary
  F-->>P: processed: false
  P-->>CI: PENDING
  S->>F: relay: POST /internal/events (ponowienia)
  F->>F: transakcja: dedup, Reconcile, processed_events
  CI->>P: GET /gates/{id}
  P->>F: GET /internal/scans/{id}/summary
  F-->>P: liczby nierozwiązanych wg severity
  P-->>CI: PASS / FAIL z powodami
```
