# R979 – Diagnose

Neue Lasche **Diagnose** in den Einstellungen (nur Admin). Sie beantwortet: Läuft der Node stabil, und wenn nicht – woran liegt es?

- **Hinweise in Worten**, das Wichtigste zuerst: unsauberes Ende des vorigen Laufs, Speichermangel, Unterspannung, Hitze, Überlast, volle Platte, auffällige Zugriffe.
- **Messwerte** jetzt und als Verlauf über zwei Stunden: Speicher frei, Speicher des Nodes, Last, Temperatur, Goroutinen, offene Dateien.
- **Starts**: Jeder Start wird vermerkt. Endete der Lauf davor ohne Abmeldung (Absturz, vom System beendet, Stromausfall), steht das dabei – mit der letzten Messung vor dem Ende und der Unterscheidung, ob nur der Node oder der ganze Pi neu gestartet ist.
- **Stromversorgung** des Raspberry Pi: Unterspannung jetzt oder seit dem Start, Drosselung.
- **Zugriffe der letzten Stunde** aus dem Protokoll des Webservers: Anfragen je Minute, Adressen mit den meisten Anfragen, Suche nach Schwachstellen fremder Software, abgewiesene Anfragen, Serverfehler, Anfragen ohne Antwort des Nodes.
- **Warnungen und Fehler des Nodes** und das Fehlerprotokoll des Webservers direkt in der Oberfläche.

Die Messreihe beginnt mit dem ersten Start auf R979; ein unsauberes Ende wird ab dem zweiten Start erkannt.
