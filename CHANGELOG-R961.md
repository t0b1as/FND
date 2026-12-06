# R961 – Ausführungen (Varianten) und Dubletten aus dem Shop-Import

**Anlass:** Beim Import von polymerschmie.de standen viele Produkte mehrfach im Marktplatz – je Variante (Farbe, Größe …) ein eigenes Angebot, dazu echte Doppel, weil der Import bei einem Stromausfall seinen Stand noch nicht gespeichert hatte.

## Neu: Ausführungen an einem Angebot
- Ein Angebot kann Ausführungen haben: `variants: [{name, price, aus}]`. Der Käufer wählt auf der Angebotsseite; der **Bestand gilt für alle Ausführungen zusammen**, der Preis je Ausführung. `aus` = gerade nicht erhältlich.
- Der Node prüft den Preis der gewählten Ausführung (Escrow `variant`, PayPal-Position `variante`); ohne Auswahl oder mit einer nicht erhältlichen gibt es keinen Kauf. Ausführung steht im Kaufvertrag, in der Verkaufsnachricht, im Kaufvermerk und in der PayPal-Position.
- Warenkorb: je Ausführung eine Position, Versand je Angebot nur einmal, gemeinsamer Bestand.
- „Angebot bearbeiten“: Feld „Ausführungen“ (eine je Zeile: `Name | Preis | aus`). Listen zeigen „ab …“.

## Shop-Import
- Je Produkt **ein** Angebot mit Auswahl (Preis = billigste erhältliche Ausführung, Bestand = Summe). Genau eine Variante → wie bisher im Titel.
- Vor dem Anlegen wird nachgesehen, ob es das Angebot schon gibt (`shop_key`) – auch wenn die Ablage es nicht kennt. Die Ablage wird alle 5 neuen Angebote gespeichert, nicht erst am Ende.

## Aufräumen der vorhandenen Dubletten
- Läuft **einmal automatisch ca. 3 Minuten nach dem Start** und über den Knopf **„Dubletten zusammenführen“** (Einstellungen → Shop-Import). Braucht den alten Shop nicht.
- Gleicher `shop_key` mehrfach: das älteste Angebot bleibt. Varianten-Angebote eines Produkts: das älteste wird zum Angebot mit Auswahl (Titel ohne Variante, Absatz „Ausführung: …“ entfernt, Bestände addiert), die anderen werden gelöscht (signierter Tombstone → verschwinden auch auf den anderen Nodes).
- Angebote mit Verkäufen werden nicht gelöscht, sondern aus dem Verkauf genommen. Bilder bleiben erhalten.

## Hinweis
Alle Pis gemeinsam aktualisieren: Ein Node vor R961 kennt keine Ausführungen und würde jede zum Mindestpreis verkaufen.
