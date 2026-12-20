# R982 – Startverhalten messen, Speicher aufschlüsseln, ein Programmfehler

- **Diagnose → Starts:** Zu jedem Start steht jetzt, welcher Abschnitt wie lange dauerte (Datenbank, P2P-Netz, Update-Prüfung, Dateispeicher, Chain laden …).
- **Diagnose → „Wofür der Node seinen Speicher braucht“:** die Stellen im Programm mit dem größten Speicherverbrauch. Wird der Speicher eng, legt der Node einmal je Lauf ein genaues Abbild unter `data/diagnose/` ab.
- **Behoben:** Die Kursabfrage (SOL/EUR, für die Börse) stürzte ab, wenn keine Kursquelle erreichbar war und noch kein Kurs vorlag – typisch kurz nach dem Start oder bei gestörtem Internet. Jede solche Anfrage endete mit einem Serverfehler und einem langen Eintrag im Protokoll. Außerdem fragt der Node die Quellen nach einem Fehlschlag jetzt eine Minute lang nicht erneut.
