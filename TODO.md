# Fundus — Offene ToDos (operativ / Ausrollung)

Diese Liste sammelt konkrete, abarbeitbare Punkte außerhalb der strategischen
Chain-Roadmap (siehe FUNDUS-ROADMAP.md). Eingeteilt nach Verifizierbarkeit:
**GRÜN** = ohne Live-System machbar, **ROT** = braucht Pi / Browser / Netz.

---

## ROT — braucht Pi / Browser / Netz (Live-Test)

### Websuche und eigener Suchindex (R895 ff.)
- [x] **R895 — Metasuche im Node** (`internal/websuche`, GRÜN getestet): DuckDuckGo,
      Mojeek, Wikipedia, SearXNG (falls vorhanden, doppelt gewichtet), Zusammenführen
      per Reciprocal Rank Fusion, 10-min-Zwischenspeicher. Seite `/suche`, KI-Chat
      Suchdienst „Fundus“. Ablageort des Index: lokal, Laufwerk unter /mnt|/media
      (nie Ausweichen auf die SD-Karte), oder anderer Pi über `/fundus/suchindex/1.0.0`.
- [ ] **ROT:** Parser gegen die echten Seiten von DuckDuckGo und Mojeek prüfen
      (nur gegen nachgebaute HTML getestet); Index-Abfrage zwischen zwei Pis.
- [x] **R896 — Crawler + Index** (GRÜN getestet, 17 Tests): eigener BM25-Index
      (Abschnitte, gestaffeltes Zusammenlegen, absturzfest), robots.txt + TDMRep,
      1 Anfrage/s je Host, nur öffentliche Adressen, MB/h-Grenze, „nur nachts“,
      Warteschlange übersteht Neustarts, angeklickte Treffer werden vorgemerkt,
      Umzug des Index beim Wechsel des Ablageorts (Kopie, dann Wechsel).
- [ ] **ROT:** Crawler auf der Pi 3 laufen lassen (RAM, Geschwindigkeit der
      USB-Platte), Umzug SD → USB-Platte mit echtem Index.
- [x] **R897 — Suchverbund** (GRÜN, Simulation mit 3 Pis/3 Websites): Rendezvous-
      Hashing je Host (1/n Wechsel bei neuem Pi), Zweitzuständiger hält Kopie,
      Links und Klicks gehen an den Zuständigen, Suche an alle Mitglieder,
      Mitglieder fallen erst nach 15 min Funkstille heraus.
- [ ] **ROT:** Verbund mit echten Pis (fundus, fnd, fundus71/72/73) prüfen.
- [x] **R899:** Mojeek nur auf Wunsch (weist automatisierte Abfragen ab); sperrende
      Dienste 30 min Pause; Crawler: Absturzschutz je Seite, Platzprüfung außerhalb
      der Sperre, 1 Arbeiter unter 1,5 GB RAM, HTML nur bis 768 KB auswerten,
      neue Arbeit weckt ruhende Arbeiter; Stand-Anzeige gibt nicht mehr auf.
- [ ] **ROT:** Ursache „Stand nicht ladbar“ nach ~160 Seiten im Journal bestätigen.
- [x] **R1000:** Fahrerbewertungen unterschrieben (`api/drive_beleg.go`).
  - Fahrer unterschreibt beim Annehmen, Kunde beim Bezahlen/Abschließen/Bewerten; die Bewertung trägt beide Unterschriften. Ohne sie zählt sie nicht, Altbestand wird entfernt.
  - Beleg (`fahr_beleg`, nur lokal) hält Fahrten 30 Tage bewertbar, auch wenn das Gesuch gelöscht ist.
  - Bewertungen gehören jetzt zum Abgleich; Prüfer beim Speichern (`bewertungPruefen`).
  - Kennungen fremder Fahrten/Fahrer und Dateinamen fremder Nodes werden in der Oberfläche nicht mehr ungeprüft eingesetzt (drive, files, groupbuy, partner, admin/WLAN).
- [ ] Fahrerprofile und Gesuche tragen nur die Unterschrift des Nodes, nicht die des Kontos.
- [x] **R999:** Treffpunkt zusätzlich über feste IP 185.103.193.128 (`tls/sni`, Zertifikat weiter gegen die Domain geprüft) – unabhängig vom DNS-Anbieter.
  - Mehrere Adressen je Einstiegspunkt werden zusammengefasst; Namensauflösung beim Verbinden höchstens 4 s.
  - Ändert sich die IP: `Einstiegspunkte` in `p2p/einstieg.go` und `bootstrap-peers.txt` anpassen.
- [x] **R998:** Treffpunkt im Internet (`p2p/einstieg.go`).
  - Node mit gültigem Zertifikat nimmt Node-Verbindungen über seine Domain, Port 443, an (nginx: WebSocket auf „/“ → 127.0.0.1:4003) und vermittelt. Domain aus dem Zertifikat, `FUNDUS_P2P_DOMAIN` überschreibt („aus“ = nie).
  - Einstiegspunkt fest im Programm und in `bootstrap-peers.txt`; angewählt erst, wenn im Heimnetz nichts gefunden wurde.
  - Durchgereicht: Dateistücke nur bis 256 KB, höchstens 5 GB am Tag (`FUNDUS_P2P_RELAY_TAG_MB`).
  - Verbindungspflege (R994) lief ohne eingetragene Startadresse nicht – startet jetzt immer.
  - WebSocket-Verbindungen (über nginx von 127.0.0.1) zählen nie als Heimnetz.
  - Anzeige der Erreichbarkeit nach Rückwahlprobe/Domain statt nach vorhandener Adresse.
- [x] **R997:** Flugdaten sichern.
  - Tabellen/Einstellungen wieder in der Hauptsicherung; Spuren (je Tag) und Typbilder (16 Pakete) einzeln in den Dateispeicher (`backup_flug.go`, Verzeichnis `flugsicherung.json`), Nachladen nach Wiederherstellung über Merker `flugdaten.nachholen`.
  - ZIP-Download `/api/v1/admin/backup/flugdaten.zip`.
  - Hauptsicherung über Zwischendatei, an Ort und Stelle verschlüsselt; Grenzen 400 MB roh / 120 MB gepackt. Vorletzte Sicherung wird freigegeben.
- [x] **R996:** Dauerhafte Spaltung der Chain nach langer Trennung (.25 baute seit Block 1.022.833 allein).
  - `chain/astmehrheit.go`: Ab 60 Blöcken je Ast gewinnt der, an dem nachweislich mehrere Validatoren bauen; sonst wie bisher erster abweichender Block. Beleg = letzte 60 Blöcke, verkettet, unterschrieben, frisch.
  - Transaktionen eines verworfenen Astes landen in `verworfene-tx-*.json`.
  - Nachladen: eigene Frist 15 min statt Rest von 60 s.
  - Wache unterscheidet „fehlt“, „eigene Chain“, „holt auf“, „baut nicht“.
  - Diagnose: Speicher des Nodes ohne eingeblendete Dateien (Chain-Datenbank zählte mit).
  - Sicherung ohne Flugdaten, KI-Bilder und Druckreste.
- [x] **R995:** Weniger Lesen und Rechnen je Seitenaufruf.
  - `storage/abgeleitet.go`: `Abgeleitet` (aufbereiteter Bestand bis zur nächsten Änderung), `ListAb`/`ListLetzte`/`Pfade` (nur Ausschnitte), `ListPrefix` liest nur noch den Bereich.
  - `api/pruefmerker.go`: Unterschriften nur einmal prüfen (Feed, Bewertungen, Zählerablesungen).
  - Feed, Fahrerkarte, Preisschätzung, Bewertungen, Postfach, Energiemarkt umgestellt. Partner: nur Umwandlung, bleibt.
  - Offen (Sicherheit): Fahrerbewertungen (`kind=drive`) sind nur vom Node, nicht vom Bewertenden unterschrieben – ein fremder Node kann welche erfinden. Braucht Unterschrift des Bewertenden und Bezug zu einer beidseitig bestätigten Fahrt.
  - Offen: cgroup_disable=memory auf den Pis (Freischalten braucht cmdline.txt + Neustart, erst nach Netzteiltausch).
- [x] **R994:** Wiederverbinden und Wache.
  - `p2p/verbindungspflege.go`: libp2p vergisst Protokolle/Adressen eine Minute nach der Trennung, der alte Pfleger wählte danach nie wieder an. Node merkt sich Fundus-Nodes selbst (`bekannte-nodes.json`, 30 Tage).
  - `api/wache.go`: Meldung bei fehlendem Validator, Alleinbau, Stillstand, Unterspannung (Diagnoseseite + Push an den Betreiber).
  - Offen: Zwischenspeicher Feed/Drive/Partner/Energiemarkt; cgroup_disable=memory auf den Pis.
- [x] **R993:** Neuaufbau der Chain in Minuten statt Stunden (Ausfall .39 am 23.12.).
  - Ursache: .39 war rund 43 h abgeschnitten, Rückbau auf Block 1.130.900 – alle Abbilder lagen darüber, Nachrechnen ab Block 1 mit voller Wurzel je Block.
  - Beim Nachrechnen eigener Blöcke Wurzel nur alle 10.000 Blöcke und am Ende (`blockNachrechnen`, `WurzelAbstand`); Zwischenabbilder; Abbilder verworfener Äste werden entfernt.
  - nginx: API antwortet beim Start mit lesbarer Meldung (`@api_nicht_bereit`).
  - Offen: Gründer .39 Unterspannung; cgroup_disable=memory macht MemoryMax auf den Pis wirkungslos.
- [x] **R992:** Dateistücke ohne JSON, schnellerer Start, Meldungen fremder Nodes.
  - `p2p/roh.go` + `filestore/roh.go`: Protokoll `/fundus/chunk/2.0.0` (Längen, Kopf, Rohdaten); Nodes vor R992 weiter über 1.0.0. Höchstens 4 zugleich, 2 je Peer.
  - Chain: Wurzel der eingelösten Quittungen/SOL-Gutschriften nur bei Änderung neu; Abbild beim Beenden; drei weiter zurückliegende Abbilder (je 10.000 Blöcke) für tiefe Rückbauten.
  - Push: Wortlaut nur von eigenen Nodes; fremde nur fester Verkaufshinweis, 6 je Stunde. Anrufe: Sperre je Absender statt je Empfänger.
  - Offen: Zwischenspeicher Feed/Drive/Partner/Energiemarkt; unbenutzte Funktionen; alte Tests; Bibliotheken.
- [x] **R991:** Offene Punkte aus der Durchsicht, zweiter Teil.
  - PayPal (`paypal_nachschlagen.go`): Meldet ein nicht vertrauter Node einen Verkauf, fragt der Verkäufer-Node die Bestellung selbst ab (GET, gleicher PayPal-Zugang nötig): Status, Empfänger, Angebot (sku), Menge, Zahlung ↔ Kauf-Kennung. Sonst „bitte prüfen" mit Grund. Kaufvermerke tragen die Bestellnummer, damit es auch über den Abgleich geht. Gegen echtes PayPal noch nicht erprobt.
  - Fassungen (`storage/fassung.go`): Änderungsdatum steht als `_stand` in den unterschriebenen Daten; `Put` stempelt Datensätze aus dem Netz nicht mehr neu; ohne Unterschrift lässt sich keine unterschriebene Fassung ersetzen; `HandleIncoming` prüft das Datum. Löschmarken eigener Einträge werden unterschrieben. Eigener Altbestand wird eine Minute nach dem Start einmal neu unterschrieben.
  - Neues Angebot: Unterschrift erst nach dem Bereinigen der Eigenschaften (vorher u. U. ungültig → auf anderen Nodes unsichtbar).
  - Bestandsabgleich (`p2p/abgleich.go`): Liste aus Kennung + Stand, dann nur Fehlendes in Paketen (250/6 MB); versteht Nodes vor R991.
  - Mempool: 300 je Konto, 1000 Plätze für unbekannte Konten, Verfall nach 6 h, Nonce-Prüfung für Transaktionen aus dem Netz. Swap-Anfragen: 10 offene, 40 je Stunde und Node.
- [x] **R990:** Offene Punkte aus der Durchsicht, erster Teil.
  - Verkäufe (`verkauf_pruefung.go`): FND-Kauf zählt nur mit passender Hinterlegung auf der Chain (Inhalts-Hash, Betrag; halber Mindestpreis als Untergrenze wegen Preisänderungen). PayPal nur von eigenem Node, Heimnetz (Adresse der Verbindung) oder mit `FUNDUS_CLUSTER_KEY`; sonst „bitte prüfen" ohne Bestandsänderung. Kaufvermerke werden vom Node unterschrieben, unbelegte zählen nicht.
  - Chain-Ablage (`schlank.go`): ab Block 1.000.000 und 20.000 Blöcke unter dem Kopf ohne ML-DSA-Unterschrift, eigener bbolt-Bereich. Nur so viel auf einmal, dass die Liste freier Seiten klein bleibt (sie wird je Block mitgeschrieben). Gründer = Archiv.
  - Chain-Abgleich: `kind=blocks` (200 Blöcke/4 MB je Anfrage), nur ein Nachladen zugleich, Rückfall auf Einzelabruf. `voll_ab` in der Antwort.
  - Validator-Set: Fenster der letzten 100 Blöcke im Speicher (Messung: 194 µs → 7 µs je Block).
  - Offen: Datei schrumpft nicht (bbolt); Alternative wäre ML-DSA nur an jedem n-ten leeren Block (Konsensänderung).
- [x] **R989:** Durchsicht des ganzen Codes (go vet, staticcheck, errcheck, ineffassign, -race; gezielt gelesen: P2P-Eingänge, Chain, Dateispeicher, Abgleich). Belegt und behoben:
  - Dateispeicher: Chunk-Kennung ungeprüft im Pfad (Schreiben außerhalb des Verzeichnisses), `store` ohne Hash-Prüfung, `delete` für jeden Peer, Absturz bei kurzer Kennung → `chunk_pruefung.go`.
  - Astwahl: Block des anderen Nodes ungeprüft → erfundener Block löste Rückbau + Neustart aus. `PruefeKonkurrenzblock`, `RueckbauErlaubt` (höchstens 17.280 Blöcke, tiefer nur beim rein eigenen Ast).
  - Abgleich nahm auch „NUR LOKAL"-Typen an (hinterlegte Wallet, Adressbuch, Partnerprofil, Zahlungen) → `netzTypen`.
  - Tunnel v1: Pfad ohne „/" → beliebiger lokaler Dienst/fremde Adresse → `tunnelPfadGueltig`.
  - Programmfehler in P2P-Beantwortern beendeten den Node → abgefangen; Fristen für Streams.
  - Chunks/Listen/Schlüssel ohne fsync bzw. direkt überschrieben → Paket `dauerhaft`; beschädigte Chunks werden erkannt, entfernt und neu geholt.
  - Chain: gescheiterter Block ließ den Zustand halb verändert zurück (`zustandZurueck`); SOL-Gutschrift seit dem letzten Abbild verhinderte den Start (`StartBruecke`).
  - `Peers()` lieferte alle je gesehenen statt der verbundenen Nodes; Bestandsabgleich nur einmal je Laufzeit.
  - nginx: CSS/JS gepackt (315 kB → 89 kB beim Erstaufruf).

### Offene Punkte aus der Durchsicht R989 (nach Dringlichkeit)
- [ ] Push-/Anrufmeldungen von jedem Node an jedes Konto (nur gedrosselt).
- [ ] Chunk-Übertragung ohne JSON/Base64 (heute ein Drittel mehr Daten, ein Mehrfaches an Speicher).
- [ ] 56 Vollscans über Datensatztypen je Anfrage (Feed, Drive, Partner, Markt) → Zwischenspeicher wie bei Angeboten.
- [ ] 52 unbenutzte Funktionen/Felder entfernen; 16 veraltete Tests anpassen.
- [ ] go-ethereum 1.14.3 und gin 1.9.1 sind alt.
- [x] **R988:** Diagnose: Adressen einordnen und einzeln untersuchen (Anlass: `curl/8.5.0` mit eingeschleustem VB-Code in der Adresszeile).
  - `diagnose_adresse.go`: 11 Angriffsmuster mit Erklärung (`diagMusterListe`), Einordnung je Adresse (`diagEinordnen`: Erfolg eines Angriffsversuchs / Passwort-Raten = rot; Schwachstellensuche abgewiesen, falscher Suchmaschinen-Name = gelb; du selbst, eigenes Netz, bestätigte Suchmaschine = grün), Rückwärtsauflösung mit Gegenprobe und 12 h Gedächtnis.
  - `GET /api/v1/admin/diagnose/adresse?ip=`: alle Anfragen der Adresse aus dem Protokoll (letzte 250), Muster mit Beispiel, Programme, Antworten.
  - Übersicht: Spalte „Einordnung", Adresse anklickbar; auffällige Adressen fallen nicht mehr aus der Liste der 15 häufigsten. „Erfolg" nur, wenn das Muster im Pfad steht (nicht bloß im Parameter einer gewöhnlichen Seite).
  - Offen: P2P-Verbindungen (libp2p) sind nicht erfasst – nur HTTP über nginx; Sperren einer Adresse aus der Ansicht; Herkunftsland/Netzbetreiber (bräuchte fremden Dienst); Protokoll reicht nur 6 MB zurück.
- [x] **R987:** Speicherspitze durch die Sicherung. Messung 71er mit R986: 85 min ohne Neustart und ohne 502/504, „falsche Daten" nur noch 2 Sammelmeldungen. Aber: Node zeitweise 608 MB, frei 70 MB; im Protokoll 2× „Sicherung fehlgeschlagen: Datenmenge über 200 MB".
  - Ursache: `buildBackupArchive` packte bis zur Grenze alles in den Arbeitsspeicher und brach erst dann ab; `backupLoop` versuchte es nach einem Fehlschlag jede Stunde neu.
  - `backupUmfang`: erst messen (ohne zu lesen), bei Überschreitung gar nicht beginnen; Meldung nennt die vier größten Einträge.
  - Fehlversuch zählt für den Tagesabstand (`LastTry`). Messdaten (diagnose/, absturz.log) werden nicht mehr gesichert.
  - „Peer-Discovery langsam" erst ab 20 s (106 von 123 Warnungen waren diese).
  - Offen: Sicherung am 71er läuft weiterhin nicht – nach der neuen Meldung entscheiden, was ausgenommen wird oder ob in eine Datei statt in den Speicher gepackt wird. Grundstand des Nodes (363 MB) weiter ungeklärt.
- [x] **R986:** Vorhaltungs-Prüfung. Messung 71er mit R985: Start 11 s (Quittungen 1,5 s, Schlüssel 2,5 s, Chain 3,5 s) – Verdacht Quittungen bestätigt. Neuer Befund im Protokoll: 80+ Warnungen „Provider lieferte falsche Daten" in einer Minute; Speicherstichprobe 16 MB Puffer + 12,6 MB `SendAndReceive`.
  - Ursache der Last: `challengeAndRewardHosting` holte je Ledger-Eintrag den GANZEN Chunk (bis 16 MiB, als JSON/Base64) – stündlich je Chunk und Provider, nach Fehlschlag alle 5 min erneut.
  - Neu `Op: "proof"`: Provider antwortet mit BLAKE3(Zufallszahl ‖ 64-KiB-Ausschnitt), Verbraucher rechnet an der eigenen Kopie nach. Ganzer Chunk nur noch als Rückfall (keine eigene Kopie / Provider vor R986), höchstens 2 je Durchgang.
  - Pause nach Fehlschlag: nicht erreichbar 30 min, nicht vorhanden 6 h, falsch 24 h. Höchstens 300 Prüfungen je Durchgang. Eine Sammelmeldung je Peer statt einer Warnung je Chunk.
  - Offen: WARUM Provider falsche Daten liefern (Chunk-Dateien nach harten Neustarts beschädigt? `storeChunkWithOwner` schreibt ohne fsync) – Zahl je Peer steht jetzt im Protokoll; Reparatur (Chunk neu verteilen) fehlt. Verbraucher ohne eigene Kopie quittieren nur noch 2 Chunks je 5 min.
- [x] **R985:** Anlaufzeit, zweiter Schritt. Messung 71er mit R984: 31–35 s (vorher 142 s); Datenbank 0,5–1,4 s. Rest: Dateispeicher „Verzeichnisse laden" 19–20 s, „Schlüssel" 6–7,5 s, Chain 3–4 s.
  - Node-Wallet: Adresse aus dem abgeleiteten Schlüssel statt zweiter Argon2-Ableitung (128 MiB) – halbiert „Schlüssel" und spart 128 MiB Spitze beim Start.
  - Quittungen (`receipts.json`): über 200 Stück werden sofort übernommen und im Hintergrund geprüft (Vermutung: die Signaturprüfung ist der 20-s-Brocken; unbestätigt).
  - Zeitmarken je Datei: Chunk-Verweise, Replikat-Wünsche, Vorhaltungs-Buch, Quittungen, übrige Verzeichnisse.
  - Abmelden der Diagnose vor dem Sichern des Suchindex: `sudo reboot` zählte als unsauberes Ende.
  - Offen: je nach Messung den tatsächlichen Brocken im Dateispeicher angehen; Astwechsel ohne Prozess-Neustart; Speicher des Nodes außerhalb der Go-Laufzeit.
- [x] **R984:** Anlaufzeit. Zeitmarken vom 71er (R983): 142 s, davon **124 s „Datenbank"** – `storage.New` löschte bei jedem Start den Feld- und den Volltext-Index (Trigramme) und schrieb sie Eintrag für Eintrag neu, obwohl `Put` sie ohnehin mitpflegt.
  - Stand-Schlüssel `/idx/_stand/<typ>`, `/inv/_stand/<typ>`: Neuaufbau nur noch, wenn er fehlt, `indexStandVersion`/Felder sich ändern oder `FUNDUS_INDEX_NEU=1`. Neuaufbau schreibt gebündelt (2000 je Stapel).
  - `HardDelete` räumt Indexeinträge mit auf (vorher blieb das dem Neuaufbau überlassen).
  - Zeitmarken im Dateispeicher (17 s, noch nicht aufgeschlüsselt): Reservierung, Verzeichnisse laden, Schlüssel, Chunks einlesen.
  - Erster Start nach dem Update baut noch einmal auf; erst der zweite ist schnell.
  - Offen: Dateispeicher 17 s nach den neuen Marken angehen; Astwechsel ohne Prozess-Neustart; Speicher des Nodes (383 MB bei Marke 361 MB).
- [x] **R983:** URSACHE der Neustart-Schleife am 71er (Journal vom 20.12.: `Main process exited, status=3` um 04:22, 04:36, 04:43): Exit 3 ist der **Astwechsel der Chain** (main.go, SetForkLoseHandler). Ablauf: Node baut zurück und startet neu → die anderen Nodes geben noch keine Auskunft („protocols not supported: /fundus/chainsync“, weil sie selbst starten) → nach 30 s baut der Validator allein auf seinem alten Stand weiter → verliert den Astvergleich erneut → Rückbau, Neustart …
  - `produktionWarten`: ohne Auskunft 30 s nur, wenn gar kein Peer verbunden ist; mit verbundenen Peers 5 min; nach einem Astwechsel 30 min (Merker `<DataDir>/astwechsel.pending`, wird entfernt, sobald der Stand der anderen erreicht ist).
  - Diagnose: geplantes Ende (`DiagnoseGeplantesEnde`) mit Grund statt „unsauber“; Hinweis bei mehreren Astwechseln in 24 h.
  - Offen: Astwechsel ohne Prozess-Neustart; warum die Pis sich untereinander zeitweise nicht erreichen (connection reset beim Aufbau); Verlauf nach R983 beobachten.
- [x] **R982:** Startverhalten und Fehlersuche:
  - Zeitmarken des Starts (`api.DiagnosePhase`, 10 Abschnitte in main.go) – in der Diagnose unter „Starts → Abschnitte“; Hinweis nennt den längsten.
  - „Wofür der Node seinen Speicher braucht“: Stichprobe der Laufzeit nach Stelle im Programm (`diagHeapTop`); wird es eng, einmal je Lauf ein Abbild unter `<DataDir>/diagnose/speicher-*.pprof` + `.txt`.
  - Gefundener Programmfehler: `shop.PriceFeed.SOLEUR` griff ohne früheren Kurs auf einen leeren Zeiger zu, sobald keine Kursquelle erreichbar war → jede Kursanfrage endete mit 500 und Stapelabzug im Protokoll. Behoben; dazu eine Minute Pause nach einem Fehlschlag aller Quellen (vorher drei Abrufe + drei Warnungen je Anfrage) und der Feed wird gesichert angelegt.
  - Geprüft ohne Befund: `go vet` über alles; Wettlauf-Prüfung (`-race`) für chain, storage, messenger, websuche, filestore und einen Großteil der API-Tests (einziger Treffer liegt im Testaufbau, nicht im Programm).
  - Offen: Ursache der Abbrüche kurz nach dem Start am 71er (Absturzbericht ab R981 abwarten bzw. Journal auswerten); Anlaufzeit ~130 s nach den Zeitmarken verkürzen.
- [x] **R981:** Stabilität 71er (904 MB RAM): Der Dienst hat `MemoryHigh=45%` (≈ 407 MB) und `MemoryMax=75%` (≈ 678 MB); der Node lag vor den Ausfällen bei 386–392 MB. 
  - `SpeicherGrenzeSetzen` (diagnose_grenze.go, Aufruf in main.go): setzt die Go-Speichermarke auf 80 % der Bremse (bzw. 60 % der Grenze, 40 % des RAM bei kleinen Rechnern ohne Dienstgrenze), außer GOMEMLIMIT ist vorgegeben.
  - Absturzbericht: `debug.SetCrashOutput` → `<DataDir>/absturz.log`; nach dem Neustart in der Diagnose (Starts). Kein Bericht nach unsauberem Ende = vom System beendet.
  - Diagnose zeigt dem Dienst angerechneten Speicher, Bremse/Grenze, Zähler „gebremst“/„beendet“ (cgroup memory.events).
  - Offen: prüfen, ob die Marke reicht; sonst Speicherbedarf des Nodes senken (was wächst nach dem Start von 110 auf 360 MB?) oder die Dienstgrenzen im Installer an kleine Pis anpassen. Anlaufzeit ~130 s.
- [x] **R980:** Diagnose nach dem ersten echten Befund vom 71er (20.12.: 5 unsaubere Enden in 24 h, davon 3 mit Neustart des ganzen Pi; vor zwei davon nur 41–54 MB Speicher frei, der Node selbst nur ~280 MB; kein Angriff – 95 % der Anfragen vom eigenen PC):
  - größte Speicherverbraucher des Systems (in jeder Messung, auch in der letzten vor einem Ausfall), eingebauter Speicher, Auslagerungsspeicher, Speicherdruck (PSI);
  - jede Messung wird gesichert (30 s statt 60 s); Warnung „Arbeitsspeicher knapp“ ins Journal;
  - Start zählt ab Prozessbeginn, Anlaufzeit wird gezeigt (beim 71er ~3 min ohne Antwort);
  - Unterspannung auch über vcgencmd/hwmon; eigene Netz-Adresse gilt nicht als auffällig; nach dem Abmelden schreibt die Messschleife nicht mehr „läuft“.
  - Offen: Ursache des Speicherverbrauchs am 71er klären (Prozessliste abwarten); ggf. Auslagerungsspeicher/zram im Installer; Anlaufzeit des Nodes verkürzen.
- [x] **R979:** Diagnose im Admin-Bereich (Einstellungen → Lasche „Diagnose“, `GET /api/v1/admin/diagnose`, `diagnose.go`, `diagnose_log.go`):
  - Selbstmessung alle 30 s (Last, Speicher frei, Speicher des Nodes, Swap, Temperatur, Goroutinen, offene Dateien, Peers), 2 h im Speicher, die letzten 15 min in `<DataDir>/diagnose.json`.
  - Starts mit Erkennung eines unsauberen Endes (Merker „läuft“ in der Datei; Pi-Neustart über /proc/uptime) samt letzter Messung davor.
  - Unterspannung/Drosselung des Pi (`get_throttled`), Datenträger.
  - Auswertung des nginx-Zugriffsprotokolls der letzten Stunde: je Minute, Status, Adressen, Suche nach Schwachstellen, Abgewiesene, 5xx, 502/504.
  - Warnungen/Fehler des Nodes als Ringspeicher hinter dem Logger; Ende des nginx-Fehlerprotokolls.
  - Hinweise in Worten (rot/gelb/grün).
  - Ideen: Antwortzeiten ins nginx-Protokoll ($request_time) und auswerten; Kernel-Meldungen (OOM) über den Helper; Verlauf über Tage; Sperren einer Adresse per Knopf.
- [x] **R978:** Aeronautik: „Flugnummer“ heißt jetzt „Flugsuche“; Suche auch nach Strecke (`FRA-BEG`, auch „FRA BEG“, „FRA>BEG“, ICAO-Kürzel): alle Flugnummern, deren Strecke bekannt ist und passt, übereinander. `GET /api/v1/aeronautik/aufzeichnung/flug?route=VON-NACH`; ohne Treffer Gegenrichtung/Nachbarstrecken als Vorschlag.
  - Grenze: Die Strecke kommt aus den Tagestabellen und nur von Flugzeugen, die an dem Tag genau eine Flugnummer flogen.
  - Arbeitsumgebung am 15.12. neu aufgebaut (Go 1.26.6 aus GitHub-Quellen, Probebau mit eigener go.mod – proxy.golang.org ist dort nicht erreichbar).
- [x] **R977:** Aeronautik/Flugnummer: eigene Vorschlagsliste statt `<datalist>` (filtert beim Tippen, übersetzt Ticket-Kürzel, zeigt Lade-/Fehlerzustand); Verzeichnis der Flugnummern wird sofort aus dem Speicher geliefert und im Hintergrund erneuert.
- [x] **R976:** Aeronautik/Flugnummer: Spuren nach Höhe eingefärbt (9 Stufen, umschaltbar auf „je Flug“); IATA-Nummer vom Ticket wird ins ICAO-Rufzeichen übersetzt (JU350 → ASL350, Tabelle `flugAirlineICAO`), sonst Vorschläge mit derselben Zahl.
  - Offen: Flüge mit abweichendem Rufzeichen (ASL35G) finden – z. B. Suche nach Route.
- [x] **R975:** Aeronautik: Werkzeug „Flugnummer“ – alle aufgezeichneten Flüge einer Flugnummer übereinander auf der Karte (`aero_flugnummer.go`, `GET /api/v1/aeronautik/aufzeichnung/flug[?nr=]`, auch über das Netz vom Pi mit Empfänger). Liste der Nummern aus den Tagestabellen, Spuren ausgedünnt (≤ 300 Punkte je Flug), neuer Flug nach 20 min Lücke.
  - Ideen: Höhenprofil der überlagerten Flüge, Einfärbung nach Höhe, Filter nach Zeitraum/Wochentag.
- [x] **R974:** Bing-Fehlerliste geklärt: alle 4xx/5xx kamen vom Link „Kaufvertrag-Vorschau“ auf jeder Angebotsseite (`/api/v1/contracts/preview`, nur für Angemeldete → 401; 502 während der Update-Neustarts) und von „Node betreten“ auf /peers. Beide Links tragen jetzt `rel="nofollow"`.
- [x] **R973:** Bing-Site-Scan: `alt`-Texte an Angebotsbildern (Titel), Seitentitel auf ~70 Zeichen begrenzt. Offen: Ursache der 13 × HTTP 5xx und 34 × 4xx für Bingbot (Protokoll auswerten).
- [x] **R972:** `X-Robots-Tag: noindex` für sitemap.xml, BingSiteAuth.xml und die IndexNow-Schlüsseldatei (Google zeigte die Sitemap als Treffer).
- [x] **R971:** Bing-Prüfung „Title too short“/„H1 tag missing“: längere Seitentitel (Start, Markt, Angebot) und je eine `<h1>` auf Startseite, Marktplatz und Angebotsseite (dort stand der Titel bisher gar nicht im Seitentext).
- [x] **R970:** Suchmaschinen: `noindex` auf allen Seiten außer `/`, `/listings`, `/listings/<id>` (render.lua). Bingbot hatte /wallet, /energy, /topology, /ki, /peers … abgerufen – inhaltsarme Werkzeugseiten.
- [x] **R969:** Bing-Bestätigung zusätzlich als Meta-Tag `msvalidate.01` im Kopf jeder Seite (render.lua, Code aus den Einstellungen, 60 s zwischengespeichert).
- [x] **R968:** Fix R967: `/api/v1/seo/datei/…` stand nicht in der Liste der ohne Anmeldung lesbaren Pfade (login_gate.go) → /BingSiteAuth.xml und der IndexNow-Schlüssel gaben 404. Merke: neue öffentliche API-Pfade dort eintragen.
- [x] **R967:** Suchmaschinen: `/BingSiteAuth.xml` (Code in Einstellungen → Shop → Suchmaschinen) und IndexNow (`internal/api/seo.go`): Schlüssel unter `/<Schlüssel>.txt`, eigene neue/geänderte/gelöschte Angebote werden gesammelt (45 s) an api.indexnow.org gemeldet; Knopf „Alle Angebote jetzt melden“. Nur mit öffentlicher https-Adresse.
- [x] **R966:** sitemap.xml: Antwortet der Node nicht rechtzeitig (3 s), kam bisher eine gültige Sitemap OHNE Angebote (253 Bytes, im Protokoll vom 11.12. zu sehen). Jetzt: letzte vollständige Fassung bzw. 503 + Retry-After; Cache 10 min statt 1 h.
- [x] **R965:** Google: Importierte Shop-Angebote mit „Shop-Seite als Original“ standen nicht in der Sitemap und zeigten per rel=canonical auf den (gekündigten) Webshop. Einstellung wird jetzt beim Speichern und nach dem Start an den vorhandenen Angeboten nachgezogen (`shopOriginalNachziehen`), ohne Feed-Adresse entfällt auch der Verweis „zur Produktseite“.
- [x] **R964:** Öffentlicher ML-DSA-Schlüssel der Releases fest eingetragen (`go/internal/update/release_pq.pub`, 2b91f9f1…572e). push-release.ps1 (Skript-Version 5) bricht ab, wenn die Schlüsseldatei nicht dazu passt.
- [x] **R963:** Messenger hybrid X25519 + ML-KEM-768 (Text, Dateien, Anruf-Signale, Partner-Freigaben, Quittungen):
  - `identity/hybrid.go`: ML-KEM-Schlüssel aus dem Konto-Seed, HybridSeal/HybridOpen (Schlüssel aus ECDH-Geheimnis + KEM-Geheimnis + Kapsel).
  - Verzeichnis (keydir): Felder `mlkem` + `ksig` (Konto unterschreibt fid|x25519|mlkem); ein belegter Schlüssel geht durch alte Fassungen nicht verloren (kein Herabstufen).
  - Nachricht: Feld `kem` (Kapsel), in der Unterschrift enthalten. Ohne ML-KEM-Schlüssel des Empfängers weiter klassisch.
  - Offen (PQ): Feed-Beitragsschlüssel (feedGeheimnis), selbst-verschlüsselte Daten/Verlauf/Partner-Schlüssel (SelfEncrypt), Fundus-ID (Ed25519) – Nachrichten-UNTERSCHRIFT ist weiter nur Ed25519.
- [x] **R962:** Wallet: Zeile „Krypto-Stack“ zeigt ab Block 1.000.000 „secp256k1 + ML-DSA-65“ (aus /api/v1/chain/pq). Ausführungen auch im Formular „Angebot anlegen“.
- [x] **R961:** Ausführungen (Varianten) an Angeboten + Dubletten aus dem Shop-Import:
  - Angebot mit `variants` (Name, Preis, aus), gemeinsamer Bestand; Auswahl auf der Angebotsseite, Preisprüfung im Node (Escrow `variant`, PayPal `variante`), Warenkorb je Ausführung, Bearbeiten-Feld.
  - Shop-Import legt je Produkt EIN Angebot an, übernimmt vorhandene (`shop_key`) statt neu anzulegen, speichert die Ablage zwischendurch.
  - `shop_zusammen.go`: vorhandene Dubletten/Varianten-Angebote zusammenführen (automatisch nach dem Start, Knopf in den Einstellungen), ohne die Quelle.
  - Offen: Bestand je Ausführung (bisher gemeinsam).
- [x] **R958:** Offene Punkte aus R957 (vor dem ersten Deploy):
      - Update-Manifeste doppelt unterschrieben (secp256k1 + ML-DSA-65). Der öffentliche
        ML-DSA-Schlüssel wird beim Release-Bau im Programm verankert (push-release.ps1 →
        fundus-admin pq-pub → -ldflags); der Seed liegt als FUNDUS_RELEASE_PQ_SEED in der
        Schlüsseldatei (beim ersten Lauf erzeugt – Datei neu sichern). Nodes mit verankertem
        Schlüssel lehnen Manifeste ohne gültige ML-DSA-Unterschrift ab. fundus-admin A2,
        push-release Skript-Version 4.
      - Newsletter-Siegel hybrid: X25519 + ML-KEM-768 (Siegel „v2:“), Schlüsseldatei und
        newsletter_herausgeber.pub mit zweitem Feld; alte Siegel bleiben lesbar.
      - Gründungs-Validatoren dürfen ihren ML-DSA-Schlüssel auch mit leerer Wallet hinterlegen.
- [ ] PQ offen: öffentlichen Release-Schlüssel (pq-pub) fest in release_pq.pub eintragen, damit
      auch lokal gebaute Programme (deploy-fundus.ps1) ihn kennen; Messenger, Dateifreigaben,
      Feed (X25519-Paarschlüssel → zusätzlich ML-KEM), selbst-verschlüsselte Daten und
      Partner-Schlüssel (hängen am X25519-Schlüssel), Fundus-ID (Ed25519); Quittungen.
- [x] **R957:** Quantensichere Unterschriften auf der Chain ab Block 1.000.000 (Konsensänderung –
      ALLE Pis müssen vorher aktualisiert sein). Hybrid: ML-DSA-65 (FIPS 204) zusätzlich zu
      secp256k1, beide müssen stimmen; Adressen und Guthaben bleiben.
      - TxPQKey (0x50) hinterlegt den ML-DSA-Schlüssel eines Kontos (erste Hinterlegung frei,
        mit Besitznachweis; Wechsel 1 FND, nur mit dem alten Schlüssel).
      - Danach braucht jede Transaktion des Kontos beide Unterschriften (65 + 3309 Byte).
      - Blöcke eines Validators mit Schlüssel tragen eine zweite Unterschrift (Commit[1]).
      - Double-Sign-Beweis gegen einen Validator mit Schlüssel braucht beide ML-DSA-Unterschriften.
      - Bis zur ersten Hinterlegung bleiben State-Wurzel und Gültigkeit unverändert.
      - Node hinterlegt selbsttätig: Node-Wallet (Seed aus node.seed, sonst node.pq im
        Datenordner – MITSICHERN) und die Wallets angemeldeter Nutzer (Seed aus den Wörtern,
        nie aus dem secp256k1-Schlüssel). Wallet-Seite zeigt den Stand, GET /api/v1/chain/pq.
      - ML-DSA: Kopie von crypto/internal/fips140/mldsa aus Go 1.26 (internal/mldsa).
- [ ] Chain: Konten ohne ML-DSA-Schlüssel bleiben so angreifbar wie bisher. ENTSCHIEDEN (8.12.2026):
      kein Einfrieren – Konten sollen auch später noch migrieren können; hinterlegte Fremd-Wallets aus der Zeit vor R957
      müssen einmal neu hinterlegt werden.
- [x] **R956:** Spiele. Betreiber lädt ein Spiel als ZIP hoch (Einstellungen → Spiele, max. 300 MB):
      index.html (auch im Unterordner) oder spiel.json bestimmt die Wurzel, übernommen werden nur
      Web-Dateien, gzip-Fassungen werden vorab erzeugt. Öffentlich unter /spiele und
      /spiele/<id> (auch ohne Anmeldung), Auslieferung über /api/v1/spiele/d/<id>/.
      Spiele laufen abgeschottet (CSP sandbox + iframe-sandbox): kein Zugriff auf Sitzung,
      Wallet oder Fundus-API, keine fremden Server.
      Bestenliste für GRAVIS: Zeit zählt nur mit Replay, das der Node nachfährt; Bestzeiten
      netzweit (Record spiel_rekord, Topic fundus.spiele, Abgleich beim Verbinden), jeder Node
      prüft selbst; je Klasse 100 Einträge, je Name die beste Zeit.
      Simulation als internal/spiele/gravis/sim eingebaut und bitgleich zum Browser gemacht
      (alle Produkte ausdrücklich gerundet, eigene Sin/Cos/Tan/Exp/Hypot/Mod) – geprüft auf
      amd64, arm64 und arm gegen wasm (TestBitgleich). Die Toleranz von 1 s entfällt.
- [ ] Spiele: nur je Pi eingespielt (kein Verteilen des ZIPs im Netz); ändert GRAVIS die Physik,
      muss internal/spiele/gravis/sim mitziehen und spielPruefer.Physik hochgezählt werden.
- [x] **R955:** Code-Durchsicht, Sicherheit der verteilten Verzeichnisse:
      - Schlüsselverzeichnis (keydir) wurde ungeprüft übernommen: Ein Peer konnte zu einer
        fremden Fundus-ID einen eigenen X25519-Schlüssel (Nachrichten mitlesen) oder eine
        andere Wallet-Adresse (Zahlung an Fundus-ID umleiten) eintragen. Jetzt: Unterschrift
        des Kontos Pflicht, Wallet-Adresse nur mit eigener Unterschrift (wsig), Eintrag unter
        der Wallet-Adresse nur mit Unterschrift des Wallet-Schlüssels (csig). Bestand wird
        beim Start geprüft; Einträge erneuern sich bei der nächsten Anmeldung.
      - Antwort auf Schlüsselanfrage/DHT wurde als beliebiger Record gespeichert (fremder Typ,
        fremde Kennung) → nur noch der angefragte, geprüfte Eintrag.
      - E-Mail-Verzeichnis: Unterschrift geprüft, belegte Adresse nicht übernehmbar.
      - Kontakte, Feed-Gruppen, Navigation, Partner-Schlüsselbund: vom Konto unterschrieben,
        kein Überschreiben mit Datenmüll/alten Fassungen; Löschmarken aus dem Netz ignoriert.
      - Newsletter-Einträge: Unterschrift schon beim Empfang geprüft; je Adresse höchstens
        eine Bestätigungsmail in 7 Tagen.
      - Mail-Code: nach 5 Fehlversuchen ungültig; höchstens 5 Bestätigungsmails je Konto/Stunde.
- [ ] Offen aus der Durchsicht: Postfach (mailbox) und Verlaufsabgleich (histsync) lassen sich
      von Peers überschreiben (Nachrichtenverlust, kein Mitlesen); peers/home_peer im keydir
      sind nicht unterschrieben (Fehlzustellung); E-Mail-Verzeichnis prüft nicht, ob die
      Adresse dem Konto gehört (wer zuerst kommt); 16 veraltete API-Tests; gofmt-Rückstand.
- [x] **R954:** Herausgeber-Schlüssel des Newsletters festgelegt (öffentlicher Teil im Release,
      newsletter_herausgeber.pub). Privaten Schlüssel auf dem Herausgeber-Pi einspielen:
      Einstellungen → Newsletter → „Diesen Node zum Herausgeber machen“ → Schlüssel einfügen.
- [x] **R953:** Verteiltes Newsletter-Adressbuch. Nach der Anmeldung wird einmal gefragt
      (Zustimmen / Nein, danke – die Anmeldung hängt nicht davon ab): Adresse ins Adressbuch,
      Newsletter zu neuen Funktionen und Änderungen. Der Eintrag geht an ALLE Nodes
      (Topic fundus.newsletter, Record newsletter_abo, Abgleich beim Verbinden), aber
      versiegelt an den Herausgeber (X25519 + XChaCha20-Poly1305) und vom Konto
      unterschrieben. Herausgeber-Node (Einstellungen → Newsletter → „zum Herausgeber
      machen“) entsiegelt, schickt Bestätigungsmail mit Link (Double-Opt-in) und versendet
      an bestätigte Adressen. Widerruf: Menü → E-Mail oder Abmeldelink. Ohne bekannten
      Herausgeber-Schlüssel wartet die Zustimmung lokal bis zur nächsten Anmeldung.
- [x] **R952:** Newsletter. Nutzer bestellen ihn mit eigenem, nicht vorausgewähltem Haken im
      E-Mail-Dialog (beim Eintragen der Adresse oder später); gilt erst nach Bestätigung per
      Code (Double-Opt-in), Zeitpunkt und Wortlaut gespeichert. Admin (Einstellungen →
      E-Mail-Versand): Abonnentenzahl, Testausgabe, Versand an alle im Hintergrund (1 Mail/3 s,
      Fortschritt), Einwilligungen als CSV. Jede Ausgabe mit Abmeldelink (Bestätigungsseite,
      ohne Anmeldung, Token) und List-Unsubscribe/One-Click (RFC 8058). Adressen bleiben je Node.
- [ ] Datenschutzerklärung/Nutzungsbedingungen um den Newsletter ergänzen (Zweck, Widerruf, Speicherdauer)
- [x] **R951:** Airline-Lackierung im Quartett wahlweise: Haken „In den Farben der Airline“
      (Standard an). Aus → nur Typ zählt wie vor R950; KI-Bilder in Airline-Farben werden
      dann durch das allgemeine Typbild ersetzt, echte Airline-Fotos bleiben. Auch bei
      Weiterleitung an den Empfänger-Pi.
- [x] **R950:** Quartett-Fotos in den Farben der Airline (Karte 8D: Lufthansa-A321 mit
      American-Airlines-Foto). Bei bekannter Airline sucht der Node auf Commons nach
      „Airline + Typ“ und nimmt nur Dateien, deren Titel Airline und Modell nennen
      (ohne Cockpit/Kabine/Triebwerk). Sonst KI-Bild des Typs in den Farben der Airline
      (eigener Zwischenspeicher je Airline). Allgemeine Typfotos/weiße KI-Bilder auf
      Airline-Karten werden ersetzt. Von Hand gewählte Typfotos und Sperren gelten weiter;
      Modus „nur Fotos“ nimmt notfalls das Typfoto.
- [ ] Commons-Treffer für Airline-Fotos an echten Tabellen prüfen
- [x] **R949:** Flugdatenaufzeichnung nach Neustart: funk-modus.sh startet den Decoder
      bis zu 2 min lang erneut (Stick beim Systemstart noch nicht bereit). Zusätzlich
      Wächter im Node: Aufzeichnung an, Empfänger vorhanden, 3 min keine Daten →
      Moduswahl neu schreiben, fundus-funk.path startet readsb neu (höchstens alle
      10 min, nicht während eines Satellitenüberflugs).
- [ ] Prüfen nach Neustart auf dem Pi: journalctl -u fundus-funk -u readsb -b
- [x] **R948:** Logo einheitlich in den Proportionen von static/logo.svg (Quartett):
      zusätzliche dicke Außenringe entfernt in Navigationsleiste (7), favicon.svg (13),
      icon.svg (5), icon-maskable.svg (6). icon-192.png und badge-96.png neu gerendert.
- [x] **R947:** Funkchat: Antwort an den, der das Gespräch begonnen hat, blieb auf
      „wartet“, solange dessen Ankündigung nicht gehört wurde (über Funk bis 30 min
      oder nie). Jetzt wird die Identität aus dem LXMF-Rückkanal (Absender weist
      sich nach der Zustellung aus) dauerhaft gemerkt und für die Antwort genutzt;
      bei unbekanntem Absender zusätzlich Pfadanfrage. Nachgestellt mit R946
      (Antwort hängt) und R947 (zugestellt).
- [x] **R946:** setup-lora.sh hing bei pip (cryptography wurde auf dem Pi aus dem
      Quelltext gebaut): cryptography/pyserial jetzt aus Debian (apt), venv mit
      --system-site-packages, pip nur für rns/lxmf, --only-binary=cryptography,
      Zeitlimits, Warten auf apt-Sperre, Fortschrittsmeldungen. Alte venv wird
      ersetzt.
- [x] **R945:** Funk über LoRa: Funkdienst fundus-rns (tools/fundus-rns.py, Python,
      Reticulum 1.6 + LXMF 1.3 in /opt/fundus/rns-venv) für RNode-Module (Heltec V3).
      RNode-Erkennung per KISS-Detect, Konfiguration aus Admin → Funk (SRD-Grenzen
      geprüft: Band, Sendezeit mit 10 % Abstand, Leistung). Funkadresse je Konto aus
      der Wallet abgeleitet (gleich auf allen Nodes), opt-in mit Anzeigename,
      Ankündigung alle 30 min. Seite /funkchat: Gespräche, „In Reichweite gehört“,
      Zustellstatus, Warteschlange bis 24 h für noch unbekannte Gegenstellen.
      Push bei eingehenden Funknachrichten. Einrichtung: tools/setup-lora.sh
      (Deploy, install.sh, Git-Update), Dienst tools/fundus-rns.service.
      Getestet: zwei Nodes + zwei Dienste über TCP-Ersatzfunk, RNode-Erkennung
      mit Pseudo-Terminal.
- [ ] Funk: Test mit beiden Heltec V3 auf echter Funkstrecke (Reichweite, Sendezeit).
- [ ] Funk Stufe 2: Fundus als Nomad-Network-Seite (Marktplatz/Feed per Funk).
- [ ] Funk Stufe 3: Notfunk-Rundrufe; Stufe 4: Messwerte/Telemetrie.
- [x] **R944:** KI-Chat: „Ungültige Anfrage“ ab 61 Nachrichten behoben – der Node
      kürzt den Verlauf (60 Nachrichten / 100 000 Zeichen), die Seite schickt nur
      die letzten 40. Antworten nur mit Bild gelten nicht mehr als „(keine Antwort)“.
      Während Prompt-Formulierung und Bilderzeugung alle 15 s ein Lebenszeichen,
      damit Proxys lange Ladezeiten nicht als tote Verbindung abbrechen (502/504).
- [ ] 502 im KI-Chat beobachten – falls er bleibt: journalctl -u fundus-node und
      nginx error.log zum Zeitpunkt ansehen.
- [x] **R943:** Eindeutige Bildwünsche („Mal mir …“, „Zeichne …“, „Erstelle ein
      Bild von …“, „draw …“) malt Fundus direkt wie /bild – unabhängig davon, ob das
      Sprachmodell das Werkzeug aufruft. Eng gefasst (Fragen wie „Wie erstelle ich
      ein Bild in GIMP?“ oder „Gib mal ein Beispiel“ gehen normal an den Chat).
      Frühere Wünsche gehen als Zusammenhang an den Prompt („jetzt in Bronze“).
      Format aus „Hochformat/Querformat“.
- [x] **R942:** KI-Chat malt auch mit Modellen, deren Werkzeugaufrufe als Text
      kommen (Qwen-XML <tool_call><function=…>, JSON, Codeblock) – erkannt,
      ausgeführt, Rohtext nicht angezeigt. Befehl „/bild [hoch|quer] …“: Sprachmodell
      formuliert nur den Prompt (ohne Werkzeuge); lehnt es ab, geht im Heimnetz die
      eigene Beschreibung direkt ans Bildmodell, von außen bleibt die Ablehnung.
      Schutzregel vor ComfyUI für alle Wege: keine Nackt-/Sexualdarstellungen
      Minderjähriger. Tests mit nachgebautem Ollama + ComfyUI.
- [x] **R941:** Bildmodell umschaltbar: SDXL (Checkpoint) oder Z-Image Turbo
      (Diffusionsmodell + Qwen3-4B-Text-Encoder + ae-VAE; UNETLoader/CLIPLoader
      lumina2, ModelSamplingAuraFlow shift 3, EmptySD3LatentImage, euler/simple,
      CFG 1, 9 Schritte; .gguf über ComfyUI-GGUF). „Verbindung testen“ liest die
      Dateien aus ComfyUI und trägt sie ein (kleine Fassung bevorzugt). Anleitung
      mit Hugging-Face-Dateien. Sprachmodell beschreibt Figuren mit Pose und
      Proportionen. Tests mit nachgebautem ComfyUI.
- [ ] Z-Image mit echter Statue auf Tobias' Grafikrechner prüfen (Anatomie).
- [x] **R940:** Vorlieben-Matching trotz Versiegelung (Weg 3): Standard zeigt nur
      „offen für Vorlieben-Matching“ (Kategorie, abschaltbar); einzelne Vorlieben
      lassen sich mit Warnung öffentlich schalten (offen inkl. Rolle, netzweit
      such- und abgleichbar). Versiegelte Profile: Abgleich über die
      öffentlichen Vorlieben, Suche findet sie, nicht öffentliche werden nur
      gezählt („erst nach Freigabe prüfbar“). Neuer Suchfilter „nur offen für
      Vorlieben-Matching“. Zwei-Node-Test: BDSM (privat) nirgends im Klartext,
      TAN (öffentlich) findbar und im Score.
- [x] **R939:** Partnerprofile verschlüsselt. Offen im Netz nur noch Geschlecht,
      Altersklasse, Grobstandort, Suchwunsch, Wallet-Kennung; Spitzname, Alter,
      Bio, Hobbys, Werte, Vorlieben, Bildung/Beruf, Bild-Kennungen und alle
      zurückrechenbaren Match-Hashes versiegelt (XChaCha20-Poly1305, Schlüssel
      aus der Identität + Epoche). Freigabe per E2E-Messenger-Nachricht
      (anfrage legt eigenen Schlüssel bei, freigabe/ablehnung/entzug; Entzug
      wechselt den Schlüssel und verteilt ihn an die Verbleibenden). Schlüsselbund
      selbst-verschlüsselt über fundus.contacts. Reiter „Freigaben“, gesperrte
      Karten mit „Profil anfragen“. Alte Klartext-Anzeigen werden nicht mehr
      weiterverteilt und beim nächsten Login versiegelt ersetzt.
      Getestet: zwei Nodes + zweites Konto auf einem Node – kein Klartext beim
      Empfänger (API und Datenbank), Anfrage, Freigabe, Suche mit Vorlieben-Filter,
      Entzug, Schlüsselwechsel.
- [ ] Partner: Bilder/Videos liegen weiter unverschlüsselt im Dateispeicher
      (nur die Kennungen sind versiegelt) – bei Bedarf Medien mit dem
      Profilschlüssel verschlüsseln.
- [ ] Partner: Kopien alter Klartext-Anzeigen auf Nodes < R939 verschwinden erst
      nach 48 h bzw. wenn die versiegelte Fassung sie ersetzt.
- [x] **R938:** Chain-Tests grün. Echter Fehler: GetEscrow kopierte
      Rücksende-Frist und Tracking-Hash nicht mit (API meldete return_deadline 0).
      BlockSync- und Validator-Test an die R477-Regel (Gründer statt lokaler
      Bootstrap-Liste) angepasst; Storage-Tests an Löschvermerk und netzweiten
      Marktplatz-Cache. Zähler per HTTP: generisches {"kwh","watt"}-Format
      wieder unterstützt, Fehlerseiten (4xx/5xx) nicht mehr ausgewertet.
      push-release.ps1 wählt die Go-Toolchain wie deploy-fundus.ps1 (≥ 1.26.11).
      go.sum (Node + Admin) nur noch mit offiziellen Einträgen; die Prüfsummen
      der neuen Module ergänzt go mod tidy über sum.golang.org (R937 enthielt
      Prüfsummen des Offline-Ersatz-Proxys → checksum mismatch otel/trace).
- [ ] **ROT:** Veraltete Tests: internal/api (Partner/Listings/Energie – 401 durch
      Login-Pflicht, 410 Energie-Token abgeschaltet, Thumbnail 512 px; Panic in
      TestAPI_EnergyTokens_Fee_Calculation bricht den Lauf ab), internal/meter
      (Rundung KWh/Watt).
- [x] **R937:** go-libp2p v0.43 → v0.52 (quic-go 0.64.1, kad-dht v0.43,
      pubsub v0.19, go-datastore v0.9.2, ds-leveldb v0.5.3); Go 1.26 (go.mod
      go 1.26.6). Einzige API-Änderung: dht.New ohne Kontext. Deploy baut mit
      der installierten Go-Version ab 1.26.11/1.27.4, sonst lädt es go1.26.11.
      Getestet: Build amd64/arm64/arm, go vet, zwei Nodes über QUIC und TCP,
      Feed-Gossip neu↔neu und neu↔alt (R936) in beide Richtungen, alter
      Datenordner mit neuem Programm.
- [x] **R936:** Sicherheits-Check: quic-go 0.54.0 → 0.54.1 (GO-2025-4017,
      Panic aus dem Netz); Deploy nimmt die neueste go1.25.x und warnt unter
      1.25.14; SCTP-Kernelmodul gesperrt (ungepatchte Kernel-Lücke Nov. 2026).
- [x] **(R937 erledigt)** Go 1.25 ist ohne Support (seit Go 1.27). Umzug auf Go 1.26/1.27
      braucht neueres go-libp2p (≥ v0.4x mit quic-go ≥ 0.59, „session ticket“-
      Panic) – eigenes Release mit Testlauf.
- [x] **R935:** Volles Systemupgrade ist Standard bei jedem Deploy
      (deploy-fundus -SystemUpgrade=$true, abschaltbar mit -SkipSystemUpgrade;
      deploy-all-pis $SystemUpgrade=$true); upgrade --with-new-pkgs,
      Lock-Timeout 300 s, needrestart ohne Rückfrage.
- [x] **R934:** webserver-update.sh: Programm erst suchen (OpenResty/nginx),
      dann Version lesen – „No such file“ stand sonst als Version da;
      klarere Meldung „kein neueres Paket“; Hinweis auf wartende Systempakete;
      deploy-all-pis: $SystemUpgrade.
- [x] **R933:** NGINX2Root (CVE-2026-123007 ff.): Fundus nutzt weder HTTP/2,
      HTTP/3, resolver, mirror/SSI noch mail/stream → nur CVE-2026-118899
      (TLS 1.3, DoS) relevant: ssl_protocols vorübergehend TLSv1.2. Deploy
      aktualisiert jetzt den Webserver (tools/webserver-update.sh, nur
      installierte Pakete, --only-upgrade; -SystemUpgrade = alles) und meldet
      den Patchstand.
- [ ] **ROT:** Sobald nginx ≥ 1.30.7/1.31.9 (OpenResty ≥ 1.31.9.x bzw.
      gepatchtes Debian-Paket) auf allen Pis: ssl_protocols wieder TLSv1.2 TLSv1.3.
- [x] **R932:** Konten-Übersicht: Schalter „Alle Wallets der Blockchain“
      (chain.AlleKonten, nur lesend): Adresse, FND, Stake, Tx-Zahl, Zuordnung
      (Konto von hier, Node-Wallet, Validator, Gebühren-Sammler), Summen.
- [x] **R931:** Fix R930: Nach „Akzeptieren“ wieder auf /tos – nginx schickt
      /tos/accept direkt an pages/tos_accept.lua (nicht an den app.lua-Router),
      dort fehlte das Vermerken beim Konto. Zudem führte das URL-kodierte
      Rücksprungziel immer auf die Startseite.
- [x] **R930:** Nutzungsbedingungen je Konto nach der Anmeldung bestätigen
      (konten.json, /api/v1/konto/tos; Lua-Guard nur mit Sitzung, Ja 10 min
      gemerkt) statt beim ersten Seitenaufruf. Einstellungen → Konten:
      Anmeldungen je Konto (erste/letzte/Anzahl), online/angemeldet/Geräte,
      Bedingungen, Wallet-Adresse + FND-Guthaben (/api/v1/admin/konten).
- [x] **R929:** Link-Vorschau: Abrufer von Facebook, WhatsApp, Telegram, X,
      LinkedIn, Discord u. a. bekommen die Seite direkt statt /tos;
      Open-Graph-Angaben (Titel, Text, Preis, Bild 512 px) für Angebote,
      Marktplatz, Aeronautik, Feed; fbclid/utm_* aus og:url entfernt.
- [ ] **ROT:** Mit dem Facebook Sharing Debugger (developers.facebook.com/tools/debug)
      prüfen und „Erneut scrapen“, damit die alte TOS-Vorschau aus dem Cache fliegt.
- [x] **R928:** Navigation (Startseite/Menü/Zugriffsleiste) je Konto statt je
      Browser: selbst-verschlüsselt beim Node (nav_prefs, fundus.contacts,
      Peer-Sync), ohne Anmeldung Standard. Aeronautik und Drive standardmäßig
      in der Zugriffsleiste. Alte Geräte-Einstellung (fundus_nav_vis) verworfen.
- [x] **R927:** Besitz eines Angebots = angemeldetes Konto ist Ersteller (API
      „mine“), nicht mehr „liegt auf diesem Node“ – Gäste sahen fremde
      Angebote als eigene (Bearbeiten/Löschen statt Kaufen). Betreiber im
      Heimnetz bearbeitet fremde Angebote seines Nodes weiter, sieht aber
      Kaufen. Hotspot-Geräte (10.42.0.x) gelten nicht mehr als Heimnetz
      (Go isLANRequest, nginx $fundus_lan).
- [x] **R926:** Marktplatz, Aeronautik und Feed ohne Anmeldung lesbar (nur
      GET; Feed zeigt Gästen nur öffentliche Beiträge). PayPal-Kauf und
      Warenkorb als Gast; Quartett-Druckdatei offen. Anlegen, Bearbeiten,
      Liken, Kommentieren, Kauf mit FND verlangen weiter ein Konto – erst dann
      kommt das Anmeldefenster, mit „Weiter ohne Anmeldung“.
- [x] **R925:** PayPal-Empfänger je Konto: nicht erreichte Nodes (Neustart,
      offline, ältere Version ohne /fundus/listing-edit/1.0.0) werden alle 3 min
      bis zu 12 h erneut versucht (⏳ → „✓ nachgeholt“); Node ohne Protokoll wird
      nach dem ersten Fehlschlag nicht für jedes Angebot erneut abgewartet;
      verständliche Fehlertexte.
- [ ] **ROT:** Node …4KbuWC auf R925 aktualisieren, dann Nachholen prüfen.
- [x] **R924:** PayPal-Empfänger je Konto: Übernehmen läuft im Hintergrund mit
      Ergebnis je Angebot (liegt auf, ✓/Fehler) und Protokollzeile; bis die
      Änderung ein Angebot erreicht, gilt der Konto-Empfänger (Anzeige und
      Zahlung auf diesem Node).
- [x] **R923:** PayPal-Empfänger je Konto (Einstellungen → PayPal): wird in
      alle Angebote des Kontos eingetragen (eigene direkt, auf anderen Nodes per
      signierter Weiterleitung) und in neue Angebote mit leerem Feld.
- [x] **R922:** PayPal in eigener Lasche (Zugang für Hotspot und Marktplatz,
      Liste der PayPal-Verkäufe eigener Angebote mit Lieferadresse). Marktplatz:
      Angebote mit PayPal-Empfänger (E-Mail/Händler-ID) lassen sich per PayPal
      bezahlen, 1 FND = 1 €, Geld direkt an den Verkäufer (payee). Betrag rechnet
      der Node; Bestand vor der Abbuchung reserviert; Kaufvermerk wie beim
      Escrow → Verkäufer-Node zieht Bestand ab, Push mit Lieferadresse.
      Warenkorb (/warenkorb, im Browser), bezahlt je Verkäufer.
- [ ] Marktplatz-PayPal im Sandbox-Modus mit zwei Konten durchspielen (payee ≠ App-Inhaber).
- [x] **R921:** Kartenrücken: „fnd.resolve.bar“ unter FUNDUS, gleich breit
      (Zeichenabstand angepasst).
- [x] **R920:** SR-71 auf dem Kartenrücken nach dem NASA-Foto (Umriss per
      GrabCut, tiefe Schatten als zweiter Ton), Spielname und „Best of“
      2,4 mm höher für mehr Platz.
- [x] **R919:** SR-71 auf dem Kartenrücken schräg von vorn oben statt
      Draufsicht – Umriss nach dem Foto des Nutzers nachgezeichnet, Gondeln mit
      feinen Linien in Hintergrundfarbe abgesetzt.
- [x] **R918:** Kartenrücken: Silhouette einer SR-71 Blackbird (Draufsicht,
      Nase rechts, eigene Umrisszeichnung) zwischen „Best of …“ und „TKM x HELIX“.
- [x] **R917:** Kartenrücken: heller Schein um das Logo (zur Mitte bis 62 %
      aufgehellt, ohne Transparenz – PDF/X-1a), Netzlinien folgen dem Schein.
- [x] **R916:** Kartenrücken: deutlicherer Verlauf (oben 90,230,130 →
      unten 12,130,72), schwarze Schrift weiter lesbar.
- [x] **R915:** Kartenrücken: Verlauf unten hell (20,150,85 statt fast
      schwarz) – schwarze Schrift bis unten lesbar.
- [x] **R914:** Kartenrücken: Logo und Schrift schwarz, Schrift Inter
      (eingebettet; FUNDUS in Black, wie jetzt auch in der Kopfzeile der
      Seite – inter-black.woff2 liegt im Paket), unter „TKM x HELIX“ der
      Erstellungszeitpunkt JJJJMMTThhmmss.
- [x] **R913:** Quartett: Entfernung mit drei Nachkommastellen (Meter); die
      Aufzeichnung speichert sie jetzt auf den Meter genau (vorher 10 m).
- [x] **R912:** Quartett für alle: auch die Druckdatei (PDF/X-1a) ohne
      Eigentümer-Anmeldung (öffentliche Endpunkte, Auftragsnummer zufällig).
      Besucher: höchstens 3 pro Stunde, nach 15 min Schluss; eine Umwandlung
      zur Zeit wie bisher; Eigentümer unbegrenzt.
- [x] **R911:** Hotspot-Diagnose in den Einstellungen: letzte Aufrufe der
      Anmeldeseite (Gerät, Adresse, Dauer, auch https-Versuche), Messung der
      Namensauflösung (jede Minute), Protokoll des Wächters, Starts seit
      Dienstbeginn. PayPal-Skript erst nach dem Laden der Seite.
- [ ] ROT: Anmeldeseite > 30 s und ERR_INTERNET_DISCONNECTED – Ursache mit der Diagnose klären.
- [x] **R910:** https vor der Freischaltung: Port 443 (außer PayPal) geht an
      den Pi (3443, eigenes Zertifikat) → Chrome/Firefox erkennen das
      Anmeldenetz und bieten „Im WLAN anmelden“ statt eines Netzfehlers;
      UDP (QUIC) als „Port geschlossen“ abgelehnt statt „verboten“
      (ERR_INTERNET_DISCONNECTED). Anmeldeseite immer unter 10.42.0.1:3088
      (Links über umgeleitete Namen machte Chrome zu https). Produkt oben,
      WLAN-Stufen darunter.
- [ ] Mit Android-Chrome prüfen: Suche aus der Adressleiste → Hinweis „Im WLAN anmelden“?
- [x] **R909:** ERR_INTERNET_DISCONNECTED: R908 beantwortete jeden Namen mit
      10.42.0.1 – Android stufte das WLAN als „ohne Internet“ ein. Jetzt echte
      Antworten, aber jede DNS-Anfrage nicht freigeschalteter Geräte geht an den
      Pi (auch bei eigenem DNS-Server); Prüfadressen von iOS/Android/Windows
      werden vorgehalten (min-cache-ttl 10 min, alle 15 min aufgefrischt).
      Kaufknopf wie die WLAN-Knöpfe (waagerecht, ohne Lastschrift). Eigene
      Produktseite /produkt auf der Anmeldeseite mit Text und bis zu 6 Bildern.
- [x] **R908:** Nicht freigeschaltete Geräte bekommen einen eigenen
      Namensdienst (Port 5300): jeder Name → 10.42.0.1 (TTL 0), nur PayPal echt –
      jede http-Adresse führt sofort zur Anmeldeseite, ohne fremden DNS.
      Verkauf ist ohne ausdrückliches Abschalten sichtbar (R904 war bis zum
      Einschalten unsichtbar), auch bei nicht erkanntem Gerät; ohne PayPal
      ersatzweise der Link; Einstellungen sagen, warum er fehlt.
- [x] **R907:** Anmeldeseite schneller: DHCP-Option 114 entfernt (verlangt
      HTTPS, iOS/Android warteten darauf), Anfragen an den Pi und nach
      draußen werden abgelehnt statt verworfen (kein Warten auf Zeitüberschreitung,
      z. B. privates DNS), DHCP authoritative + Rapid Commit, keine
      IPv6-Antworten, vor der Freischaltung 5/20 statt 2 Mbit/s, Angebot direkt
      in der Seite. Wächter startet nach einem Update mit neuer Fassung neu.
- [ ] Anmeldeseite mit iPhone und Android messen (Zeit bis zum Fenster).
- [x] **R906:** Node-Übersicht zeigt je Node die Adresse im Heimnetz und den
      freien Platz des Datenträgers (% und GB, unter 10 % rot).
- [x] **R905:** Index auf anderem Pi: Status klappte, jede Suche wurde
      abgewiesen, wenn der Index-Pi nur im Verbund war (nicht „anbieten“).
      Jetzt dürfen eigene Pis desselben Kontos immer suchen; Speichern prüft
      das gleich mit; die Auswahlliste fragt auch eigene Pis und
      Verbund-Mitglieder, die gerade nicht direkt verbunden sind.
- [x] **R904:** Verkauf auf der Hotspot-Anmeldeseite: FLIGHT QUAD 32 (9,90 €,
      einstellbar) als PayPal-Sofortkauf – Lieferadresse aus dem PayPal-Konto
      (GET_FROM_FILE), Zahlung von PayPal bestätigt, Beleg mit Adresse in
      hotspot-verkaeufe.jsonl, Push an den Eigentümer, Verkaufsliste mit
      „versendet“ in den Einstellungen – oder Link auf eine Produktseite.
- [ ] Hotspot-Verkauf im Sandbox-Modus mit echtem Telefon durchspielen.
- [x] **R903:** Karten (Leaflet) liefen beim Scrollen über die Titelzeile –
      eigener Stapelkontext. Quartett-Fotos ganz aufs Feld skaliert statt
      beschnitten, in voller Auflösung eingebettet (JPEG 96/95); Commons-Fotos
      bis 3840 px (Original, wenn kleiner), alte 800-px-Fotos werden im
      Hintergrund nachgeladen; Typenliste lädt 512-px-Vorschau (?klein=1).
- [x] **R902:** 59 × 91: Tiefschwarz – dunkle Flächen (K ≥ 90 %) mit mindestens
      40 % Cyan, reines Schwarz als C40 K100; Schrift und Linien bleiben reines K.
      FLIGHT QUAD 64 bei 59 × 91 wieder wählbar. Fotos mit Beschnitt nur bis zum
      Sicherheitsabstand (3 mm innerhalb der Schnittkante), Feldgrund läuft weiter.
- [x] **R901:** Quartett 59 × 91 mm genau nach Vorlage WIRmachenDRUCK
      („32 Karten + 1 Deckblatt“): nur FLIGHT QUAD 32 (66 Seiten à 65 × 97 mm),
      QR-Feld unten rechts und Druckerei-Vermerk am rechten Rand der Titelkarte
      frei, unterste Zeilen mit 3 mm Abstand auch an den 5-mm-Ecken, Dateiname
      „Spieletitel_Komponente_Sprache.pdf“.
- [x] **R900:** Index/Warteschlange alle 2 min sichern, beim Beenden des Nodes
      sauber schließen; Bandbreitenkonto übersteht Neustarts; Go-Speichergrenze
      85 % von MemoryHigh/Max (gegen Ausbremsen durch systemd); Anzeige „im Index“.
- [x] **R898 — Speicher und tote Seiten** (GRÜN, 27 Tests): Höchstgröße und
      Mindestrest (automatisch: SD höchstens 2 GB, 5 GB frei; Laufwerk bis 1 GB),
      Crawler pausiert, voller Pi nimmt im Verbund nichts Neues an; Zusammenlegen
      nur mit Platz; Verdichten ab 1/3 Gelöschtem (absturzfest); Neulesen
      veralteter Seiten; 404/410/401/403 sofort raus, Netzfehler/5xx nach 3
      Versuchen über mind. 5 Tage; Weiterleitung ersetzt die alte Adresse.
- [ ] Später: Aufräumen von Seiten, für die ein Pi nach Mitgliederwechsel nicht
      mehr zuständig ist (heute bleiben sie liegen; die Suche entfernt Doppel).

### Verdienst-System (Storage/Transfer → FND, kombiniertes Modell)
Modell (festgelegt): **Storage-Nachweis (Quittungen) + Block-Produzent verteilt**.
Rate: **1 FND pro TB und Monat** (Speicher) bzw. pro TB (Transfer). Verdienst wird
NEU ERZEUGT (Inflation akzeptiert), NICHT vom Fee-Collector gebucht.
- [x] **Phase 2a — Quittungs-Primitive** (`chain/receipt.go`, GRÜN): signierte
      Receipts (Fetch/Store), Konsument unterschreibt, Selbst-Quittung abgelehnt,
      Manipulation bricht Signatur. 7 Angriffs-Tests.
- [x] **Betreiber-Wallet konfigurierbar** (`FUNDUS_STORAGE_REWARD_ADDR`): wohin der
      Verdienst gebucht wird; Validierung + Fallback auf Node-Adresse.
- [x] **Phase 2b — Quittungen im Transfer-Pfad** (Code fertig, Live-Test ROT):
      store/fetch geben ProviderAddr zurück; Konsument signiert nach Empfang eine
      Receipt und sendet sie per Op=="receipt"; Provider nimmt nur Quittungen an,
      die ihn als Provider ausweisen. filestore.Config bekommt WalletPrivKey +
      RewardAddr. Telemetrie-Zählen bleibt, echter Nachweis = Quittungen.
- [x] **Phase 2c — Quittungs-Speicher** (`receiptstore.go`, GRÜN): persistenter
      receiptStore mit ReceiptID-Dedup, PendingBytes, Settle, atomarer Persistenz.
      5 Tests (Add/Dedup, PendingBytes, Settle, Persistenz, kaputte Datei).
- [ ] **Phase 2b LIVE-TEST (2 Pis):** Datei auf Pi-A hochladen (wird zu Pi-B
      repliziert) → Pi-B sammelt Store-Quittung; Datei auf Pi-B abrufen → Pi-A
      sammelt Fetch-Quittung. `receipts.json` auf beiden prüfen. Selbst-Quittung
      (eigener Chunk) darf NICHT gezählt werden.
- [x] **Phase 3 — Mint-Tx + Block-Reward** (Code fertig, Live-Test ROT):
      TxStorageReward (0x25) mintet FND gegen verifizierte Quittungen (1 FND/TB),
      Reward geht an Receipt.Provider. Anti-Replay über State.redeemedReceipts
      (im State-Root committet, Version 0x05). Produzent baut den Reward-Tx aus
      receiptStore, fügt ihn beim /produce voran; nach Block werden Quittungen
      gesettlet. Inflation gewollt, kein festes Limit (rein proportional).
      7 Tests (Mint, Replay, Selbst-Quittung, Manipulation, Multi-Provider, Fee).
- [ ] **Phase 3 LIVE-TEST:** Nach Datei-Transfer zwischen 2 Pis `/produce` auf dem
      Provider-Pi aufrufen → Block enthält TxStorageReward → Provider-Saldo steigt
      (1 FND/TB). Zweiter `/produce` darf dieselben Quittungen NICHT erneut minten.
      Anderer Pi muss den Block akzeptieren (State-Root inkl. redeemedReceipts).

### Ausrollung & Chain-Setup
- [ ] `go test ./...` auf dem Pi — validiert den ganzen aufgelaufenen Stapel
      (Job-Suche, Fairness, Thumbnails, Messenger-Verlauf, i18n-Backend).
- [ ] Fee-Collector-Wallet auf 256-MiB-Node NEU erstellen + Doppel-curl-Konsistenztest.
      ⚠ JETZT MIT BLAKE3 (Phase 2.4): Die alte KanonischeFeeCollector in
      config/validate.go ist eine Keccak-Altadresse. fnd-wallet gibt jetzt eine
      BLAKE3-Adresse aus (= Chain-Adresse). Diese als neue Konstante eintragen,
      sonst läuft der Node mit einer per-Seed nicht reproduzierbaren Adresse.
- [ ] Finalen Genesis mit neuer Fee-Collector-Adresse + Hash extern verankern.
- [ ] **Multi-Node-Sync live testen (2 Nodes):** beide müssen denselben Genesis-Hash
      loggen; Node 2 holt beim Connect die Blöcke von Node 1 auf (Aufhol-Sync); ein
      /chain/produce auf Node 1 propagiert live zu Node 2 (TopicBlocks). Prüfen:
      gleiche Höhe + Head-Hash + Saldo. Abweichender Genesis muss Sync ablehnen.
- [ ] **Messenger↔Marktplatz live:** Inserat mit aktiver Messenger-Identität erstellen
      → contact_pub_key landet im Record; auf der Detailseite "Verkäufer anschreiben"
      öffnet den Messenger mit vorausgewähltem Kontakt; verschlüsselte Nachricht kommt
      beim Verkäufer an. (Partner: pubKey-Lookup über P2P noch offen.)
- [ ] `-AdminPass` beim Deploy setzen.
- [ ] Messenger-Hook für Juror-Benachrichtigung (escrow.dispute_opened).

### i18n / Frontend Live-Verifikation
- [ ] Jede umgebaute Lua-Seite im Browser rendern (besonders render.lua, settings,
      wallet, partner, admin — dort viele `]] .. t() .. [[`-Konkatenationen; ein
      Fehler in render.lua betrifft JEDE Seite).
- [ ] Sprachumschaltung testen: Burger-Menü → Sprach-Untermenü → `de`/`en` wechseln,
      Cookie `fundus_lang` greift, alle Keys lösen auf (kein roher Key sichtbar).
- [ ] Emoji-Panel live: `fetch('/static/emoji-data.json')` lädt, 2415 Emojis
      rendern/filtern flüssig. (Rendering ist auf 200 Buttons gedeckelt mit
      "+N · Suche eingrenzen"-Hinweis → Performance abgesichert; nur noch
      visueller Check nötig.)

---

## GRÜN — ohne Live-System machbar

### Daten-Uploads (User liefert Datei, dann baue ich)
- [ ] **CLDR-Emoji-Annotationen hochladen** (de.xml + en.xml, ggf. fr/es/it aus
      `cldr-common/common/annotations/`). Dann generiere ich `emoji-data.json` neu
      mit vollständigen, mehrsprachigen Keywords für ALLE ~2400 Emojis — aktuell
      haben nur ~535 gängige auch deutsche Stichwörter, der Rest nur EN-Unicode-Namen.
      → macht die Emoji-Suche durchgängig mehrsprachig + beliebig erweiterbar.
- [ ] **BIP39 english.txt hochladen** (vollständige 2048-Wörter-Liste; aktuell nur
      510 Wörter im Node) — nötig für korrekte Wallet-Seed-Phrasen.

### i18n-Pflege
- [ ] Optional: kurierte deutsche Keywords schrittweise auf mehr Emojis ausweiten
      (Alternative zu CLDR, falls keine Datei geliefert wird — mehr Handarbeit).
- [ ] Neue Sprache hinzufügen ist vorbereitet: `locales/<code>.lua` aus TEMPLATE.lua
      kopieren, `i18n.SUPPORTED` erweitern, Label+Flagge in `lang_menu_html`.
      (640 Keys pro Sprache sind die vollständige Vorlage.)

### Chain-Weiterarbeit (Details in FUNDUS-ROADMAP.md §2)
- [x] 2.1 Fee-Collector als Single Source of Truth — erledigt (+5 Tests).
- [x] 2.2 Escrow-State-Machine: Storno/Rücksende als Chain-Tx 0x35–0x37 — erledigt (+8 Tests).
- [x] 2.3a Energie-Zertifizierung (Tx 0x22/0x23): Mengenverbuchung aus signierten
      Zählerständen, lückenlose Kette, +10 Tests — erledigt.
- [x] 2.4 Wallet-Ableitung auf BLAKE3 angeglichen (identity + fnd-wallet), Cross-Check-
      Test gegen chain.PubkeyToAddress — erledigt. ⚠ Fee-Collector-Neuableitung nötig (ROT).
- [ ] 2.3b Energie-Handel: Zertifikate handeln (Erzeuger-Minimum, Angebot/Nachfrage,
      Verbraucher zahlt Erzeuger). Setzt auf CertifiedTotal auf.
- [x] 2.5 Wallet→Chain-Brücke: BuildSignedTransfer/BuildSignedTx + POST /chain/send
      (serverseitig aus Seed signieren), +3 Tests — erledigt.
- [x] Multi-Node-Grundlage: deterministischer Genesis (CanonicalGenesis) + Block-Sync
      (P2P chainsync: Aufhol-Sync + Live-Propagation), +3 Tests — erledigt (GRÜN).
- [x] Energy-Schichtung: diskrete Tokens pro Periode (commodity_certify→unsettled,
      commodity_settle 0x24→settled+gepruned) + Rohdaten-Hash-Anker; lokaler PeriodStore
      (meter/rawstore.go: ClosePeriod-Commitment + DeletePeriod nach Settlement).
      +9 Tests — erledigt (GRÜN).
- [ ] Energy-Verdrahtung (ROT/Integration): meter-Ingest → PeriodStore.Append →
      periodischer ClosePeriod → commodity_certify-Tx (via BuildSignedTx); Aufräum-Job
      ruft DeletePeriod, sobald der Token on-chain Settled ist.
- [x] 2.5b contract.go-Escrow-Aktionen (open/confirm/cancel/submit-return/confirm-return)
      via submitEscrowTx + BuildSignedTx an die eigene Chain gebunden (Tx 0x30/0x31/
      0x35/0x36/0x37) — war bereits umgesetzt, in diesem Durchgang verifiziert.
- [x] Vertragsvorschau echt: buildContractData lädt jetzt den echten Escrow (GetEscrow)
      + verknüpftes Listing (content_hash-Lookup) statt Platzhalter; escrowGet liefert
      echte Escrow-Daten; Vorschau + HTML-Template auf eigene Chain (1,8 %, Fundus-Chain,
      Chain-ID dynamisch) statt Gnosis. +2 Tests (escrowStateString, uToFNDFloat).

---

## ERLEDIGT (diese Sitzungen)
- [x] Netzweite Job-Suche (Gebote/Gesuche) + File-Suche-Limit.
- [x] Vollständige i18n aller 23 Seiten (DE+EN, 640 Keys synchron).
- [x] Sprach-Untermenü im Burger-Menü.
- [x] Emoji-Picker auf vollen Unicode-Satz (2415) mit mehrsprachiger Suche + Lazy-Load.
- [x] Chain 2.1: Fee-Collector Single Source of Truth (+5 Tests).
- [x] Chain 2.2: Escrow Storno/Rücksende-Flow als Chain-Tx 0x35–0x37 (+8 Tests).
- [x] Chain 2.3a: Energie-Zertifizierung (meter_register 0x23 + commodity_certify 0x22, +10 Tests).
- [x] Messenger-Lesebestätigungen (WhatsApp-Häkchen): P2P-Quittungen (auto-delivered +
      read beim Chat-Öffnen), Status persistiert (UpdateReceipt), Häkchen + Zeitstempel-
      Tooltip in den Bubbles. Live-Test des P2P-Roundtrips steht aus (ROT).
- [x] Chain 2.4: Wallet-Adressableitung (identity + fnd-wallet) auf BLAKE3 angeglichen,
      identisch zur Chain. Cross-Check-Test (+3 Tests). ⚠ Fee-Collector neu ableiten (ROT).
- [x] Chain 2.5: serverseitiges Signieren — BuildSignedTransfer/BuildSignedTx + /chain/send
      (aus Seed ableiten→Nonce→signieren→Mempool), +3 E2E-Tests.
- [x] Multi-Node: deterministischer Genesis (jeder Node gleicher Hash) + P2P-Block-Sync
      (Aufhol-Sync beim Connect + Live-Propagation) + Genesis-Hash-Schutz, +3 Tests.
- [x] Energy-Schichtung: diskrete Energie-Tokens pro Periode mit Rohdaten-Hash, settle→
      prune (commodity_settle 0x24); lokaler Rohdaten-Store (meter/rawstore.go), +9 Tests.
- [x] Energy verallgemeinert: explizites Einheiten-Feld (Unit: Ws/ml/g/Wh/L) getrennt
      vom Commodity, in MeterRecord+CommodityToken+Register-Payload, Token erbt vom Zähler,
      +2 Tests. (Jetzt eingezogen, solange Chain frisch — später wäre es ein Hard Fork.)
- [x] EnergyToken→CommodityToken umbenannt (Typ/ID/Payloads/Tx-Konstanten/Verben),
      da der Token jetzt alle Rohstoffe abbildet. Tx-Werte 0x22/0x23/0x24 unverändert.
- [x] Messenger↔Marktplatz: Verkäufer/Inserent direkt anschreiben. whoami-Endpoint
      (+1 Test), pubKey-Einbettung beim Inserieren (Listings+Jobs), Kontakt-Buttons
      (listing_show+job_show), openChatFromURL im Messenger (?to=&key=). Shop=
      automatischer FND-Wechseldienst (kein Kontakt nötig). Partner=Anonymitäts-
      design, pubKey nicht eingebettet (eigener P2P-Lookup nötig, ROT).
- [x] Doku-Konsistenz: alle falschen Krypto-Kommentare gefixt (blake2b/SHA-256→BLAKE3,
      blake2bSum256/blake2b256→blake3Sum256), Single-Node→Single-Producer präzisiert.
- [x] Vertragsvorschau + escrowGet an die eigene Chain gebunden (echte Escrow+Listing-
      Daten statt Stub, Fundus-Chain statt Gnosis), +2 Tests.
- [x] Storage-Sekundärindex (storage/index.go): generischer Feld-Index `wert→id` für
      exakte Lookups in O(1) statt linearem Scan. Erster Nutzer: content_hash→Listing
      (Vertragsvorschau). Bei Put/Delete gepflegt, beim Start (re)gebaut, +6 Tests.
      Erweiterbar via indexedFields-Map.
- [x] Invertierter Trigramm-Index (storage/invindex.go) für skalierbare Volltextsuche:
      Text→Trigramme (runensicher, Umlaute), Query→Trigramm-Schnittmenge=Kandidaten,
      dann exakter strings.Contains-Verify → bit-identisch zur linearen Suche, aber nur
      Kandidaten geladen statt aller Records. Kategorie-Term für Browsing ohne Suchbegriff.
      search+jobsearch umgestellt; Limit von destruktivem In-Loop-Abbruch auf
      Sortieren-dann-Deckeln geändert (relevanteste statt willkürliche Treffer). Bei
      Put/Delete gepflegt, beim Start gebaut. +6 Tests (inkl. Index==Linear-Property).
