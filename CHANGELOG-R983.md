# R983 – Neustart-Schleife durch Astwechsel der Chain

**Ursache der wiederholten Neustarts:** Liegt ein Node auf dem unterlegenen Ast der Chain, baut er zurück und startet neu. Danach wartete er nur 30 Sekunden auf Auskunft der anderen Nodes. Kam keine – etwa weil die anderen selbst gerade starteten –, baute er allein auf seinem alten Stand weiter, unterlag beim nächsten Vergleich erneut und startete wieder neu.

- Ein Validator baut ohne Auskunft der anderen jetzt erst nach 5 Minuten, wenn Peers verbunden sind, und nach einem Astwechsel erst nach 30 Minuten oder sobald er den Stand der anderen erreicht hat. Ganz allein (kein Peer verbunden) bleibt es bei 30 Sekunden.
- Die Diagnose nennt einen Neustart wegen Astwechsels beim Namen, statt ihn als unsauberes Ende zu zählen, und warnt, wenn es mehrfach am Tag passiert.

Alle Pis gemeinsam aktualisieren.
