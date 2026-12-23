# R996

## Behoben: gespaltene Chain nach langer Trennung
- War ein Validator lange allein, konnte die Chain für immer gespalten bleiben: Nach der alten Regel zählte nur der erste abweichende Block. Jetzt gilt nach längerer Trennung der Ast, an dem nachweislich mehrere Validatoren bauen. Der abgeschnittene Node wechselt von selbst und lädt nach.
- Transaktionen aus dem verworfenen Teil werden in einer Datei abgelegt.
- Das Nachladen vieler Blöcke läuft bis zu 15 Minuten am Stück statt höchstens einer.

## Meldungen
- „Validator fehlt“ unterscheidet jetzt: wirklich weg, auf eigener Chain, holt auf, online ohne zu bauen.
- „Peer-Discovery langsam“ erst ab zwei Minuten.

## Speicher und Sicherung
- Der angezeigte Speicher des Nodes enthielt Teile der Chain-Datei, die das System jederzeit freigeben kann. Sie stehen jetzt getrennt da.
- Flugaufzeichnungen, KI-Bilder und Reste von Druckaufträgen sind nicht mehr in der Sicherung.
- Reste abgebrochener Druckaufträge werden beim Start gelöscht.
