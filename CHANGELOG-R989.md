# R989 – Sicherheit und Datenbestand

Ergebnis einer Durchsicht des gesamten Codes. **Dringend empfohlen, vor allem für Nodes am Internet. Alle Nodes gemeinsam aktualisieren.**

**Geschlossene Lücken** (jeder verbundene fremde Node konnte sie nutzen)
- Dateien auf dem Node löschen, unter falscher Kennung ablegen oder außerhalb des Speicherverzeichnisses schreiben.
- Den Node mit einer einzigen Anfrage beenden.
- Den Node mit einem erfundenen Block dazu bringen, seine Chain zurückzubauen und neu zu starten.
- Lokale Datensätze (hinterlegte Wallet, Adressbuch, Partnerprofil) überschreiben oder löschen.
- Über den Tunnel Dienste erreichen, die nur lokal lauschen.

**Datenbestand**
- Dateien überstehen einen harten Neustart; beschädigte Teilstücke werden erkannt und aus dem Netz neu geholt.
- Scheitert ein Block, läuft die Chain ohne Neustart weiter.
- Eine SOL-Gutschrift kurz vor einem Neustart verhindert den Start der Chain nicht mehr.

**Netz und Tempo**
- Als verbunden gelten nur noch Nodes, die es sind. Nach einer Trennung wird der Bestand erneut abgeglichen.
- Skripte und Stile werden gepackt übertragen (rund ein Viertel der Datenmenge).
