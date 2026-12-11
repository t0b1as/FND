# R966

- `sitemap.xml`: Kam die Liste der Angebote nicht rechtzeitig vom Node, wurde eine gültige Sitemap ohne Angebote ausgeliefert. Jetzt gibt es in dem Fall die letzte vollständige Fassung, sonst 503 mit Retry-After – Suchmaschinen holen sie dann später erneut. Zwischenspeicherzeit 10 Minuten statt 1 Stunde.
