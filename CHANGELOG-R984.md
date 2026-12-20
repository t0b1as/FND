# R984 – Schnellerer Start

Der Node brauchte auf einem kleinen Pi über zwei Minuten zum Starten und nahm in dieser Zeit keine Anfragen an. Fast die gesamte Zeit ging dafür drauf, den Suchindex der Angebote und Jobs bei jedem Start zu löschen und neu zu schreiben.

- Der Suchindex wird beim Start nicht mehr neu aufgebaut; er wird ohnehin bei jeder Änderung mitgepflegt. Ein Neuaufbau erfolgt nur noch einmalig nach diesem Update, bei geändertem Indexaufbau oder mit `FUNDUS_INDEX_NEU=1`.
- Ein nötiger Neuaufbau schreibt gebündelt statt Eintrag für Eintrag.
- Endgültig gelöschte Datensätze verschwinden sofort aus dem Suchindex.
- Die Diagnose schlüsselt den Start des Dateispeichers genauer auf.

Der erste Start nach dem Update dauert noch einmal so lange wie bisher.
