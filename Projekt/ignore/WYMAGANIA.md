# Wymagania na ocenę z projektu (ZTP)

Źródło: `wymagania.pdf` (w tym folderze). Wymagania się kumulują: na 4.0 trzeba spełnić także 3.0 i 3.5.
Podział na moduły musi wynikać z problemu, a nie z liczby wymaganej na ocenę.
Jeśli wymaganie nie ma sensu w projekcie, nie realizować na siłę: napisać do prowadzącego na Teams i w zgłoszeniu, dlaczego pominięte.

## 3.0
- [x] Co najmniej jeden moduł z bazą danych i REST API.
- [x] Reguły pilnowane w modelu domenowym.
- [x] Testy jednostkowe: dla każdej istotnej reguły scenariusz pozytywny i negatywny.

## 3.5
- [ ] Co najmniej dwa moduły komunikujące się przez REST.
- [ ] Kontrakt modułu.
- [x] Rozróżnione rodzaje błędów dla wywołującego: złe dane, naruszona reguła, konflikt stanu.
- [ ] Testy integracyjne: każdy przypadek użycia testowany przez kontrakt, z prawdziwą bazą danych.
- [ ] Architektura dobrana do typu modułu.
- [x] Ciągłość pracy z agentem AI: stan pracy zapisany w repozytorium i wczytywany automatycznie na początku każdej sesji.

## 4.0
- [ ] Co najmniej trzy moduły.
- [ ] Co najmniej dwa protokoły komunikacji, w tym MCP.
- [ ] Architektura wnętrza modułu bardziej złożona niż same warstwy (porty i adaptery, CQRS albo event sourcing).
- [x] Ochrona przed równoległymi zmianami, sprawdzona testem.
- [ ] Zdarzenia nie giną przy awarii, a powtórzone żądanie nie wykona się drugi raz.
- [ ] Dwie decyzje architektoniczne w formie ADR, opisane w sprawozdaniu.
- [x] Testy architektoniczne.

## Jakość kodu (każdy poziom)
- Nazwy z języka dziedziny, domena niezależna od bazy i frameworka.
- Zgodność z DRY, KISS, YAGNI, SOLID, czytelne testy, standardy i konwencje języka.
- Słaba jakość obniża ocenę nawet o cały stopień. Bardzo słaba = projekt niezaliczony.

## Moduły
- Podział jasno widoczny w kodzie: każdy moduł w osobnym projekcie, pakiecie albo folderze, z własnym modelem i kontraktem.
- Moduł poboczny (np. płatności, powiadomienia) może mieć uproszczoną implementację kontraktu, bez prawdziwej integracji.

## Kod
- Repozytorium w organizacji prowadzącego na GitHubie (dostęp po ankiecie na Delcie).
- Kod powstaje stopniowo, w wielu commitach. Projekt wgrany jednym commitem nie jest oceniany.
- Uruchomienie jednym poleceniem, opisanym w README.
- Technologia dowolna, frontend niewymagany, AI dozwolone.
- Oceniana jest wersja repozytorium przesłana na Delcie.

## Sprawozdanie
Plik w tym samym repozytorium, do 5 stron tekstu, diagramy poza limitem. Musi wskazywać, gdzie i jak spełniamy wymagania na deklarowaną ocenę. Do wyboru, np.:
- problem i wzorzec analityczny,
- istotne reguły: miejsce w kodzie i test, który je sprawdza,
- podział na moduły i architektura z uzasadnieniem,
- kontrakty modułów,
- mapa modeli i połączeń,
- model C4 (kontekst, kontenery, komponenty),
- ADR-y: co zyskujemy, co tracimy,
- odpowiedź na pytanie z pola „Co chcę zbadać”, z wynikami.

Obniża ocenę: lanie wody, niska wartość merytoryczna, ogólne opisy wzorców i technologii, powtórzenia, tekst pasujący do dowolnego projektu.
