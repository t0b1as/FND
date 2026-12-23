# R994

## Behoben
- Nach einer Netzunterbrechung von mehr als einer Minute wählte ein Node die anderen nicht mehr von sich aus an. Er merkt sich bekannte Fundus-Nodes jetzt selbst, auch über einen Neustart hinweg, und versucht es weiter. Ist gar keiner verbunden, alle 45 Sekunden.
- Wer sich mit diesem Node verbindet, zählt sofort als Peer.

## Neu: Wache
- Der Node meldet per Push und auf der Diagnoseseite:
  - ein Validator baut keine Blöcke mehr
  - dieser Node baut allein weiter
  - die Chain steht still
  - Unterspannung
- Gemeldet wird beim zweiten Befund in Folge (nach rund fünf Minuten), dann höchstens einmal am Tag, und mit Entwarnung. Einen fehlenden Validator meldet nur ein Node, nicht alle.

## Kleineres
- Auch die Verwaltung zeigt beim Start des Nodes eine lesbare Meldung statt „Unexpected token '<'“.
- „Live-Block verworfen“ erscheint beim Aufholen nicht mehr als Warnung.
