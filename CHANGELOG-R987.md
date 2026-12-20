# R987 – Sicherung belastet den Arbeitsspeicher nicht mehr

War der zu sichernde Bestand größer als erlaubt, las der Node ihn trotzdem bis zur Grenze in den Arbeitsspeicher, brach ab und begann eine Stunde später von vorn.

- Die Sicherung misst den Umfang jetzt vorab und beginnt bei Überschreitung gar nicht erst. Die Meldung nennt die größten Einträge.
- Nach einem Fehlschlag wird erst am nächsten Tag erneut versucht.
- Messdaten der Diagnose werden nicht mehr mitgesichert.
- Die Meldung „Peer-Discovery langsam" erscheint nur noch, wenn die Suche wirklich hängt.
