# R959 – Shop-Spiegel und Suchmaschinen

## Shop-Import (neu)
- Einstellungen → **Shop**: Produkte eines Webshops als Marktplatz-Angebote übernehmen.
- **Squarespace** (Adresse der Shop-Seite, z. B. `https://www.polymerschmie.de/shop`): einmaliger Import zum Umzug. Gelesen wird `?format=json` (Liste seitenweise, dann jedes Produkt), Rückfall auf die Produktseite (og:title, product:price:amount, og:image, data-variants). Kein Verweis auf die alte Shop-Seite, kein canonical. Ein erneuter Import ergänzt nur, löscht nie.
- **Eigener Feed** (`/feed.json`, polymerschmiede-shop): auch als laufender Spiegel (Änderungen übernehmen, entfernte Produkte löschen, optional canonical auf die Shop-Seite).
- Je Produkt ein Angebot, **je Variante ein eigenes** (Fundus kennt einen Preis je Angebot). Angelegt unter dem angemeldeten Konto (creator_sig); Änderungen wie beim Bearbeiten (Node-Signatur), Löschen per signiertem Tombstone.
- Bilder vom Shop-Host bzw. Squarespace-CDN, einmal geladen (FileStore, Redundanz 1 wie im Formular), Vorschaubild 200 px im Datensatz.
- Versandkosten aus dem Feed, sonst aus der Einstellung (Standard 4,90 €). Ohne Selbstabholung (`pickup:false`) nur Versand – bei PayPal serverseitig erzwungen.
- Bestand nur übernommen, wenn er sich in der Quelle ändert; unbegrenzt → einstellbare Stückzahl (Standard 10).
- Neue Produkte brauchen die angemeldete Identität des Kontos; sonst „wartend“, nachgeholt sobald das Konto angemeldet ist.
- Schutz: leere Quelle löscht nichts. Digitale Produkte standardmäßig ausgelassen.
- Endpunkte: `GET/POST /api/v1/admin/shopspiegel`, `POST …/abgleich`, `POST …/entfernen`. Datei: `<DataDir>/shop-spiegel.json`.
- Neues Paket `internal/shopspiegel` (Feed, Squarespace-JSON/HTML, Text→HTML, Kategorien; mit Tests).

## Kategorien
- Neu: **Ersatzteile**, **Zubehör**, **3D-Druck** (Formular, Bearbeiten, Detailseite, Filter, de/en).

## Suchmaschinen
- `<title>` je Seite (Angebotstitel statt immer „FUNDUS“).
- Angebotsseiten mit schema.org-Produktdaten (JSON-LD: Preis, Verfügbarkeit, Zustand, Bild).
- `rel=canonical` auf die Shop-Seite nur beim laufenden Spiegel eines eigenen Feeds (Standard aus).
- `/sitemap.xml` (alle bekannten, nicht verkauften Angebote, ohne Shop-Originale) und `/robots.txt`.
- `/listings` enthält eine vorab gerenderte Linkliste (bis 60 Angebote), die die Netzsuche anschließend ersetzt.
- Neuer öffentlicher Lese-Endpunkt `GET /api/v1/listings/sitemap`.

## Nicht kompiliert im Entwicklungscontainer
- `internal/shopspiegel` mit `go test` geprüft; `shop_spiegel.go`/`listing_sitemap.go` gegen nachgebildete Schnittstellen typgeprüft. Vollständiger Build läuft wie immer in `push-release.ps1`.
