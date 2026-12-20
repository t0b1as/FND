# R981 – Speichergrenze des Dienstes, Absturzbericht

- **Ursache der Hänger auf kleinen Pis:** Der Dienst darf nur einen Teil des Arbeitsspeichers nutzen (Bremse bei 45 %, Ende bei 75 %). Der Node hielt sich nicht daran, weil er die Grenze nicht kannte – er wuchs bis an die Bremse, wurde vom System ausgebremst und antwortete nicht mehr.
- **Abhilfe:** Der Node liest die Grenze beim Start und hält seinen Speicher darunter (Marke bei 80 % der Bremse). Eine eigene Vorgabe über `GOMEMLIMIT` hat Vorrang.
- **Diagnose:** zeigt den dem Dienst angerechneten Speicher, Bremse und Grenze und wie oft gebremst bzw. beendet wurde.
- **Absturzbericht:** Bricht der Node mit einem Programmfehler ab, steht die Meldung nach dem Neustart in der Diagnose unter „Starts“. Fehlt sie nach einem unsauberen Ende, hat das System den Prozess beendet.
