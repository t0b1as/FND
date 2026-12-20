# R985 – Start weiter verkürzt

- Die Adresse der Node-Wallet wird aus dem bereits abgeleiteten Schlüssel gebildet, statt die aufwendige Schlüsselableitung ein zweites Mal laufen zu lassen. Das spart beim Start mehrere Sekunden und 128 MiB Arbeitsspeicher.
- Ein großer Bestand an Quittungen wird sofort geladen und im Hintergrund geprüft.
- Die Diagnose misst das Laden des Dateispeichers je Datei.
- Ein geordneter Neustart des Pi wird nicht mehr als unsauberes Ende gezählt.
