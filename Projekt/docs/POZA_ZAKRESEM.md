# Świadomie poza zakresem

Rzeczy, których projekt celowo nie robi, z powodem lub obejściem. Decyzje z uzasadnieniem są w
[STATUS.md](STATUS.md#decyzje-materiał-do-sprawozdania), a zmiany względem zgłoszenia w
[sprawozdaniu](SPRAWOZDANIE.md#7-zmiany-względem-zgłoszenia).

- Interfejs użytkownika: brak frontendu, tylko REST i MCP.
- Powiadomienia: e-mail, Slack itp. o nowych znaleziskach.
- Pełna analiza Terraform: zmienne, moduły, terraform plan. Inne formaty (Kubernetes, CloudFormation).
- Zarządzanie politykami: osobne progi dla repozytoriów i ich edycja (jedna polityka w konfiguracji).
- Raporty, statystyki i historia trendów.
- Automatyczne naprawy i sugestie poprawek w kodzie.
- Unieważnianie tokenów przed wygaśnięciem (wylogowanie, czarna lista) i refresh tokeny: token żyje 10 minut, zmiana ról działa od następnego logowania.
- Zmiana i reset hasła, usuwanie kont, limit prób logowania.
- Findings: paginacja listy, historia zmian statusu (audyt), zmiana severity znaleziska po zmianie reguły (zostaje z pierwszego wykrycia).
- Findings: uwierzytelnianie wywołań /internal między modułami (chroni je tylko sieć Dockera, gateway ich nie wystawia).
- HTTPS i zarządzanie sekretami: lokalnie HTTP i domyślne wartości w docker-compose (do nadpisania w .env).
- Scanning: wyliczanie wartości (zmienne, locals, moduły, count/for_each, bloki dynamic) i pliki .tf.json; takie wartości są nieznane i nie dają naruszeń.
- Scanning: ustawienia na poziomie konta (np. aws_ebs_encryption_by_default), przez co nieszyfrowany wolumin może być fałszywym alarmem (analityk akceptuje ryzyko).
- Scanning: zmiana nazwy pliku daje nowe znalezisko (fingerprint z pliku), lista skanów i ich usuwanie, limit rozmiaru żądania ponad 1 MiB i zdarzenia ponad 32 MiB (duże repozytoria skanować w częściach).
- Scanning: reguły obejmujące kilka zasobów (np. kubełek bez osobnego aws_s3_bucket_public_access_block), bo parser nie buduje grafu zasobów; polityki IAM z jsonencode i data source (wartość nieznana).
- Auth: właściciele repozytoriów (kto może skanować które repozytorium); ochroną jest rola viewer po rejestracji i nadawanie prawa do skanu przez administratora.
- Scanning: podgląd i ręczne ponawianie odrzuconych zdarzeń outboxa (zostają w tabeli z last_error).
- Policy: historia werdyktów i werdykt dla konkretnego commita (findings trzyma tylko aktualny stan repozytorium, więc skan zastąpiony nowszym dostaje FAIL z prośbą o nowy skan), cache odpowiedzi findings.
- Gałęzie: findings nie rozróżnia gałęzi, dwie gałęzie tego samego repozytorium dzielą znaleziska (skan jednej rozwiązuje znaleziska drugiej). Obejście: w CI podawać repozytorium jako np. acme/infra@gałąź.
- MCP: sesje, powiadomienia serwer → klient, zasoby i prompty (tylko narzędzia, tryb bezstanowy), OAuth dla klientów MCP (token JWT wklejany ręcznie, żyje 10 minut).
- Kontrakty: własne odpowiedzi gatewaya (401 bez tokena, 404 dla /internal, 502 gdy moduł nie działa) nie są w kontraktach modułów; testy gatewaya nie walidują kontraktu. Generowanie kodu z OpenAPI (kontrakt pisany ręcznie, pilnowany testami).
