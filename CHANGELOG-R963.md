# R963 – Messenger quantensicher verschlüsselt (hybrid)

- Nachrichten (Text, Dateien, Anruf-Signale, Partner-Freigaben, Quittungen) werden zusätzlich zu X25519 mit **ML-KEM-768** verschlüsselt. Der Nachrichtenschlüssel entsteht aus beiden Geheimnissen – wer nur X25519 bricht, liest nichts.
- Jedes Konto bekommt seinen ML-KEM-Schlüssel selbsttätig (aus dem Konto-Seed abgeleitet, auf jedem Gerät derselbe) und stellt ihn unterschrieben ins Schlüsselverzeichnis, sobald es auf einem R963-Node angemeldet ist.
- Hybrid wird verschlüsselt, sobald der Empfänger einen solchen Schlüssel im Verzeichnis hat; sonst wie bisher. Ein einmal bekannter Schlüssel kann nicht durch eine alte Fassung des Eintrags verdrängt werden.
- Alle Pis gemeinsam aktualisieren: Ein Node vor R963 kann hybride Nachrichten nicht lesen.
- Noch nicht hybrid: Feed, selbst-verschlüsselte Daten (Verlauf, Kontakte, Partner-Schlüssel), Fundus-ID/Unterschriften.
