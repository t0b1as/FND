# R999

## Treffpunkt auch bei DNS-Ausfall erreichbar
- Nodes kennen den Treffpunkt jetzt zusätzlich über seine feste IP-Adresse. Fällt der DNS-Anbieter der Domain aus, finden sie ihn trotzdem.
- Das Zertifikat wird auch auf diesem Weg gegen die Domain geprüft.
- Antwortet ein Nameserver nicht, wartet der Node beim Verbinden höchstens 4 Sekunden auf ihn.
