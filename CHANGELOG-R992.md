# R992

## Dateien zwischen Nodes
- Dateistücke gehen als Rohdaten über die Leitung statt als Text in JSON: ein Viertel weniger Datenmenge, deutlich weniger Arbeitsspeicher auf beiden Seiten.
- Höchstens vier große Übertragungen zugleich, zwei je Node.
- Nodes vor R992 werden weiter auf dem früheren Weg bedient.

## Start und Chain
- Die Prüfsumme über eingelöste Quittungen wird nur neu berechnet, wenn sich etwas geändert hat, nicht mehr nach jedem Block.
- Beim Beenden legt der Node seinen Stand ab; der nächste Start rechnet nichts mehr nach. Greift ab dem zweiten Neustart mit R992.
- Drei weiter zurückliegende Stände bleiben liegen, damit ein tiefer Rückbau nicht die ganze Chain nachrechnen muss.

## Meldungen
- Titel und Text einer Push-Meldung gelten nur noch, wenn sie von einem eigenen Node des Empfängers kommen. Von anderen Nodes kommt höchstens ein fester Hinweis auf einen möglichen Verkauf.
- Anrufmeldungen: Ein störender Node kann echte Anrufe nicht mehr stummschalten; Namen werden gekürzt und bereinigt.
