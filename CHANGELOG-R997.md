# R997

## Flugdaten sind gesichert
- Die Rekordtabellen für das Quartett sind Teil der täglichen Sicherung.
- Spuren und Flugzeugbilder werden einzeln, verschlüsselt und nur bei Änderung gesichert. Die Spur von heute folgt morgen.
- Nach dem Wiederherstellen auf einem neuen Pi holt der Node sie von selbst nach.
- Einstellungen → Sicherung zeigt den Stand und bietet alle Flugdaten als ZIP zum Herunterladen an.

## Sicherung allgemein
- Braucht deutlich weniger Arbeitsspeicher; die Grenze liegt jetzt bei 400 MB (gepackt 120 MB).
- Bricht nicht mehr ab, wenn sich eine Datei währenddessen ändert.
- Die beiden neuesten Sicherungen bleiben erhalten, ältere werden freigegeben. Bisher blieben alle liegen.
