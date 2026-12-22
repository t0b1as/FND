# R990 – Verkäufe geprüft, Chain wächst langsamer

**Verkäufe**
- Ein Kauf mit FND verringert den Bestand nur noch, wenn die Hinterlegung dazu auf der Chain steht. Vorher genügte die Behauptung eines beliebigen Nodes.
- PayPal-Verkäufe gelten, wenn sie dieser Node, ein Node im Heimnetz oder einer mit demselben Verbundschlüssel meldet. Andere erscheinen in den Einstellungen als „bitte prüfen“ und ändern den Bestand nicht.

**Chain**
- Blöcke, die mehr als 20.000 zurückliegen, werden ohne ihre zweite Unterschrift abgelegt. Der frei werdende Platz nimmt die neuen Blöcke auf.
- Die Gründungs-Validatoren behalten alles; von ihnen laden neue oder lange abwesende Nodes die Chain. Umstellbar mit `FUNDUS_CHAIN_ARCHIV`.
- Fehlende Blöcke kommen in Paketen statt einzeln.

Alle Nodes gemeinsam aktualisieren. Eine Rückkehr zu einer Fassung vor R990 ist nach dem Ablegen nur eingeschränkt möglich: Alte Fassungen finden die schlank abgelegten Blöcke nicht.
