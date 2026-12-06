# R960 – Shop-Import aus Squarespace

Baut auf R959 auf (Shop-Spiegel, Kategorien, Suchmaschinen). Neu bzw. geändert:

- **Squarespace als Quelle**: Adresse der Shop-Seite (z. B. `https://www.polymerschmie.de/shop`) – einmaliger Import zum Umzug. `?format=json` (Liste seitenweise, dann jedes Produkt), Rückfall auf die Produktseite (og:title, product:price:amount, og:image, data-variants). Bilder vom Squarespace-CDN erlaubt.
- Importierte Angebote ohne Verweis auf die alte Shop-Seite, kein canonical → stehen in `/sitemap.xml`.
- Ein Import **löscht nie**; Löschen entfernter Produkte nur beim laufenden Spiegel eines eigenen Feeds („Automatisch abgleichen“).
- Versandkosten einstellbar (Standard 4,90 €), wenn die Quelle keine nennt.
- canonical auf die Shop-Seite standardmäßig aus.
- Einstellungskarte heißt „Shop-Import“, Knopf „Jetzt importieren“ speichert vorher.
- Wartende Produkte (Konto nicht angemeldet) werden nachgeholt, sobald das Konto angemeldet ist – auch ohne laufenden Abgleich.

Details zu R959 siehe CHANGELOG-R959.md (die dortige Beschreibung des Shop-Imports entspricht bereits diesem Stand).
