# R967 – Bing und IndexNow

- **Bing-Bestätigung:** Einstellungen → Shop → „Suchmaschinen“: Code aus `BingSiteAuth.xml` eintragen (oder den ganzen Dateiinhalt einfügen). Der Node liefert die Datei dann unter `/BingSiteAuth.xml` aus.
- **IndexNow:** Der Node meldet eigene neue, geänderte und gelöschte Angebote selbst an Bing, Yandex und weitere (nicht Google). Der Schlüssel entsteht von selbst und ist unter `/<Schlüssel>.txt` abrufbar. Änderungen werden 45 Sekunden gesammelt und in einem Aufruf gemeldet. Knopf „Alle Angebote jetzt melden“ für den Anfang.
- Gemeldet wird nur, wenn der Node seine öffentliche https-Adresse kennt. Abschaltbar.
