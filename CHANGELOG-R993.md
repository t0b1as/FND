# R993

Enthält alles aus R992.

- Muss ein Node seine Chain nach einem tiefen Astwechsel ganz neu aufbauen, dauert das Minuten statt Stunden. Bei eigenen, schon geprüften Blöcken wird die Zustandsprüfsumme nur noch alle 10.000 Blöcke und am Ende verglichen.
- Der Neuaufbau legt Zwischenstände ab. Nach einem Neustart geht es dort weiter, nicht wieder bei Block 1.
- Zwischenstände eines verworfenen Asts werden entfernt.
- Fortschritt steht im Protokoll.
- Während der Node startet, zeigt die Oberfläche eine lesbare Meldung statt „Unexpected token '<'“.
