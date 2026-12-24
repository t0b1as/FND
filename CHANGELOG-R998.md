# R998

## Nodes finden sich auch außerhalb des Heimnetzes
- Ein Node mit eigener Domain und gültigem Zertifikat ist jetzt Treffpunkt: Andere Nodes erreichen ihn über Port 443, ohne Einstellung am Router.
- Er macht Nodes miteinander bekannt, damit sie sich direkt verbinden. Klappt das nicht, reicht er Kleines durch. Große Dateistücke gehen nur direkt, insgesamt höchstens 5 GB am Tag.
- Alle Nodes kennen fnd.resolve.bar als Startadresse. Im Heimnetz verbinden sie sich weiter direkt.

## Behoben
- Das Wiederverbinden nach einer Trennung (R994) lief auf Nodes ohne eingetragene Startadresse nicht.
- „Direkt erreichbar“ stand auch dann da, wenn niemand durchkam. Die Anzeige beruht jetzt auf einer echten Prüfung.
