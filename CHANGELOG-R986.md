# R986 – Vorhaltungs-Prüfung ohne Datenübertragung

Um zu prüfen, ob ein anderer Node eine eingelagerte Datei noch hält, wurde bisher jedes Teilstück vollständig zurückgeholt – stündlich, und nach einem Fehlschlag alle fünf Minuten. Auf kleinen Nodes belegte das Arbeitsspeicher und Leitung.

- Der andere Node beweist jetzt einen zufällig gewählten Ausschnitt mit einer Prüfsumme; übertragen werden nur noch wenige Bytes.
- Nach einer fehlgeschlagenen Prüfung wird nicht mehr alle fünf Minuten wiederholt, sondern je nach Grund nach 30 Minuten, 6 oder 24 Stunden.
- Das Protokoll nennt je Node die Zahl der beanstandeten Teilstücke statt einer Warnung je Teilstück.

Alle Nodes gemeinsam aktualisieren; gegenüber älteren Nodes wird in begrenztem Umfang weiter wie bisher geprüft.
