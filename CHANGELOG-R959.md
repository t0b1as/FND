# R959 – Shop-Spiegel und Suchmaschinen

## Shop-Spiegel (neu)
- Einstellungen → **Shop**: Feed-Adresse eines eigenen Webshops (`/feed.json`, z. B. polymerschmiede-shop), PLZ, PayPal-/FND-Empfänger, Abgleich-Intervall, Kategorie-Zuordnung.
- Der Node legt je Produkt ein Angebot an, **je Variante ein eigenes** (Fundus kennt einen Preis je Angebot). Angelegt unter dem angemeldeten Konto (creator_sig), danach Änderungen wie beim Bearbeiten (Node-Signatur), entfernte Produkte per signiertem Tombstone.
- Bilder nur vom Shop-Host, einmal geladen (FileStore, Redundanz 1 wie im Formular), Vorschaubild 200 px im Datensatz.
- Bestand wird nur übernommen, wenn er sich **im Shop** ändert – Verkäufe in Fundus werden nicht überschrieben. Unbegrenzter Shop-Bestand → einstellbare Stückzahl (Standard 10).
- Neue Produkte brauchen die angemeldete Identität des Kontos; ohne Anmeldung bleiben sie „wartend“ und werden beim nächsten Lauf mit Anmeldung angelegt.
- Schutz: Leerer Feed löscht nichts. Digitale Produkte standardmäßig ausgelassen.
- Angebote tragen `shop_url`/`shop_name`; die Detailseite zeigt „Auch im Webshop erhältlich“. Ohne Selbstabholung (`pickup:false`) nur Versand – auch serverseitig bei PayPal erzwungen.
- Endpunkte: `GET/POST /api/v1/admin/shopspiegel`, `POST …/abgleich`, `POST …/entfernen`. Datei: `<DataDir>/shop-spiegel.json`.
- Neues Paket `internal/shopspiegel` (reine Logik, mit Tests).

## Kategorien
- Neu: **Ersatzteile**, **Zubehör**, **3D-Druck** (Formular, Bearbeiten, Detailseite, Filter, de/en).

## Suchmaschinen
- `<title>` je Seite (Angebotstitel statt immer „FUNDUS“).
- Angebotsseiten mit schema.org-Produktdaten (JSON-LD: Preis, Verfügbarkeit, Zustand, Bild).
- `rel=canonical` auf die Shop-Seite bei gespiegelten Angeboten (abschaltbar).
- `/sitemap.xml` (alle bekannten, nicht verkauften Angebote, ohne Shop-Originale) und `/robots.txt`.
- `/listings` enthält eine vorab gerenderte Linkliste (bis 60 Angebote), die die Netzsuche anschließend ersetzt.
- Neuer öffentlicher Lese-Endpunkt `GET /api/v1/listings/sitemap`.

## Nicht kompiliert im Entwicklungscontainer
- `internal/shopspiegel` mit `go test` geprüft; `shop_spiegel.go`/`listing_sitemap.go` gegen nachgebildete Schnittstellen typgeprüft. Vollständiger Build läuft wie immer in `push-release.ps1`.
