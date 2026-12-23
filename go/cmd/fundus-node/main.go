package main

import (
	"sync/atomic"
	"context"
	"errors"
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"fmt"
	mrand "math/rand"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/fundus/node/internal/api"
	"github.com/fundus/node/internal/chain"
	"github.com/fundus/node/internal/config"
	"github.com/fundus/node/internal/filestore"
	"github.com/fundus/node/internal/helperproto"
	"github.com/fundus/node/internal/llm"
	"github.com/fundus/node/internal/meter"
	"github.com/fundus/node/internal/identity"
	"github.com/fundus/node/internal/p2p"
	"github.com/fundus/node/internal/platform"
	"github.com/fundus/node/internal/shop"
	"github.com/fundus/node/internal/storage"
	"github.com/fundus/node/internal/topology"
	"github.com/fundus/node/internal/update"
)

// Version wird beim Build gesetzt: go build -ldflags="-X main.Version=R001"
var Version = "R001"

func main() {
	// -------------------------------------------------------------------------
	//  Logger
	// -------------------------------------------------------------------------
	log, _ := zap.NewProduction()
	// R979: Warnungen und Fehler zusätzlich für die Diagnose-Seite mitschreiben.
	log = log.WithOptions(zap.WrapCore(func(c zapcore.Core) zapcore.Core {
		return zapcore.NewTee(c, api.DiagnoseLogCore())
	}))
	defer log.Sync()

	// Einmalige Wartungsbefehle vor dem normalen Start prüfen.
	// --migrate-chain: alte JSON-Blöcke in den binären Blockstore migrieren und
	// beenden (kein Node-Start). Bequem, weil fundus-node ohnehin auf dem Pi liegt.
	if len(os.Args) > 1 && os.Args[1] == "--migrate-chain" {
		runMigrateChain(log)
		return
	}
	// --reset-chain: bewusster Chain-Neustart (z.B. Testnetz). Die alte Chain
	// wird GESICHERT (umbenannt), nicht gelöscht. Node vorher stoppen.
	if len(os.Args) > 1 && os.Args[1] == "--reset-chain" {
		runResetChain(log)
		return
	}

	log.Info("Fundus Marketplace Node starting")

	// -------------------------------------------------------------------------
	//  Konfiguration
	// -------------------------------------------------------------------------
	cfg := config.Load(log)
	cfg.MustValidate(log)
	// R839: Energie-Einstellungen aus der Oberfläche haben Vorrang vor der
	// fundus.env – hier, bevor der Zählerleser angelegt wird.
	api.EnergieEinstellungenLaden(cfg)
	log.Info("Config loaded",
		zap.String("dataDir", cfg.DataDir),
		zap.Int("port", cfg.Port),
		zap.Int("p2pPort", cfg.P2PPort),
	)

	// Gerät erkennen und die Grenzen danach setzen (R670). Vorher standen sie
	// fest im Code und waren auf einen Pi 4 mit 4 GB gemünzt.
	prof := platform.Erkenne()
	identity.SetECDHConcurrency(prof.ECDHGleich)
	api.SetThumbLimits(prof.DecodePixel, prof.ThumbGleich)
	api.SetPlatform(prof)
	log.Info("Gerät erkannt",
		zap.String("modell", prof.Modell),
		zap.Int("ram_mib", prof.RAMMiB),
		zap.Int("kerne", prof.Kerne),
		zap.String("klasse", prof.Klasse),
		zap.Int("bildpixel_max", prof.DecodePixel),
		zap.Int("vorschau_gleichzeitig", prof.ThumbGleich),
		zap.Int("ecdh_gleichzeitig", prof.ECDHGleich),
		zap.Int("anmeldungen_gleichzeitig", prof.LoginGleich),
		zap.Int("lastgewicht", prof.BalanceAnteil),
	)

	// -------------------------------------------------------------------------
	//  Hauptkontext
	// -------------------------------------------------------------------------
	ctx, cancel := signal.NotifyContext(context.Background(),
		syscall.SIGTERM, os.Interrupt)
	defer cancel()

	api.DiagnosePhase("Konfiguration") // R982
	// -------------------------------------------------------------------------
	//  Storage
	// -------------------------------------------------------------------------
	// Bereitgelegte Wiederherstellung einspielen – VOR dem Öffnen der Datenbank.
	// R981: Absturzbericht in eine Datei (für die Diagnose) und der Go-Laufzeit
	// die Speichergrenze des Dienstes mitteilen, bevor sie hineinläuft.
	api.DiagnoseAbsturzEinrichten(cfg.DataDir)
	api.SpeicherGrenzeSetzen(log)
	api.ApplyStagedRestore(cfg.DataDir, cfg.SeedFile, log)
	store, err := storage.New(cfg.DataDir, log)
	if err != nil {
		log.Fatal("Storage init failed", zap.Error(err))
	}
	defer store.Close()
	log.Info("Storage ready", zap.String("path", cfg.DataDir))

	api.DiagnosePhase("Datenbank") // R982
	// -------------------------------------------------------------------------
	//  P2P-Node
	// -------------------------------------------------------------------------
	node, err := p2p.NewNode(ctx, cfg, store, log)
	if err != nil {
		log.Fatal("P2P node init failed", zap.Error(err))
	}
	defer node.Close()

	// Signaturpruefung fuer eingehende Records aktivieren: der Store nutzt
	// die VerifySignature-Methode des Nodes (Peer-ID → Public Key → Verify).
	store.SetSignatureVerifier(node.VerifySignature)
	store.SetSigner(node.ID().String(), node.SignData) // R991

	if err := node.Bootstrap(ctx); err != nil {
		log.Warn("Bootstrap incomplete (running standalone)", zap.Error(err))
	}
	log.Info("P2P node ready",
		zap.String("peerID", node.ID().String()),
		zap.Strings("addrs", node.Addrs()),
	)

	api.DiagnosePhase("P2P-Netz") // R982
	// -------------------------------------------------------------------------
	//  Dezentraler Update-Empfänger
	// -------------------------------------------------------------------------
	// Maßgeblich ist die Build-Revision (api.NodeRevision). main.Version war fest
	// "R001" – jede Release-Version hätte damit als "neuer" gegolten und der Node
	// hätte sich nach jedem Update erneut aktualisiert.
	currentRev := api.NodeRevision
	updater := update.New(update.Config{
		CurrentVersion: currentRev,
		InstallDir:     cfg.DataDir + "/../", // /opt/fundus
		RestartCmd:     "systemctl restart fundus-node",
	}, log)

	// applyViaHelper reicht ein (bereits signatur-geprüftes) Manifest an den
	// privilegierten fundus-helper (root) zur Ausführung. Der gehärtete Node
	// (ProtectSystem=strict, NoNewPrivileges) kann selbst weder nach /opt/fundus
	// schreiben noch den Dienst neu starten. Der Helper prüft die Signatur zur
	// Sicherheit ein zweites Mal (Tor gegen kompromittierten Node).
	applyViaHelper := func(m *update.Manifest) error {
		manifestJSON, err := json.Marshal(m)
		if err != nil {
			log.Error("Update: Manifest serialisieren", zap.Error(err))
			return err
		}
		if !helperproto.Available() {
			log.Error("Update: fundus-helper nicht verfügbar — Update kann nicht angewendet werden (Helper installieren/starten)")
			return fmt.Errorf("fundus-helper nicht verfügbar")
		}
		log.Info("Update: an fundus-helper übergeben", zap.String("version", m.Version))
		resp, err := helperproto.Do(helperproto.Request{
			Action:   helperproto.ActionApplyUpdate,
			Manifest: string(manifestJSON),
		})
		if err != nil {
			log.Error("Update: Helper-Aufruf fehlgeschlagen", zap.Error(err))
			return err
		}
		if !resp.OK {
			log.Error("Update: Helper meldet Fehler", zap.String("error", resp.Error))
			return fmt.Errorf("%s", resp.Error)
		}
		log.Info("Update: vom Helper angewendet — Node wird neu gestartet", zap.String("version", m.Version))
		return nil
	}

	// Gefundene Updates werden ANGEBOTEN (Einstellungen → Software-Update) und
	// nur mit FUNDUS_UPDATE_AUTO=true sofort installiert.
	pendingUpdate := &update.Pending{}

	// R664: Die automatische Installation lässt sich jetzt im Betrieb
	// umschalten – über eine Datei, die auch der Webserver und die
	// Einstellungen kennen. Die Umgebungsvariable gilt weiterhin und hat
	// Vorrang, damit eine bewusst gesetzte Vorgabe nicht aus der Oberfläche
	// heraus abgeschaltet werden kann.
	autoDateiPfad := filepath.Join(cfg.DataDir, "update-auto.enabled")
	autoAktiv := func() bool {
		if cfg.UpdateAuto {
			return true
		}
		_, err := os.Stat(autoDateiPfad)
		return err == nil
	}

	offerUpdate := func(m *update.Manifest) {
		pendingUpdate.Set(m)
		if autoAktiv() {
			// Versetzter Start (R664): Ohne Verzögerung würden alle Nodes des
			// Netzes dasselbe Update zur selben Minute einspielen und sich
			// gleichzeitig neu starten. Das Netz wäre für Minuten leer. Bis zu
			// 20 Minuten Streuung verteilt das.
			wartezeit := time.Duration(mrand.Int63n(int64(20 * time.Minute)))
			log.Info("Update wird automatisch installiert",
				zap.String("version", m.Version),
				zap.Duration("in", wartezeit.Round(time.Second)))
			go func() {
				select {
				case <-time.After(wartezeit):
				case <-ctx.Done():
					return
				}
				_ = applyViaHelper(m)
			}()
			return
		}
		log.Info("Update verfügbar – installieren unter Einstellungen → Software-Update",
			zap.String("version", m.Version), zap.String("aktuell", currentRev))
	}

	// P2P-empfangene Updates: Signatur ist geprüft → anbieten.
	updater.SetOnUpdate(offerUpdate)
	// Update-Nachrichten vom P2P-Netz verarbeiten
	node.SetTopicHandler(p2p.TopicUpdate, updater.HandleMessage)

	// Git-Polling: holt periodisch das signierte Manifest von der konfigurierten
	// URL (z.B. GitHub raw). Bei einem gültigen, neueren Manifest wird es (a) per
	// P2P weiterverbreitet (schnelle Ausbreitung im Netz) und (b) über den Helper
	// angewendet. So erwischt es auch Nodes, die beim Broadcast offline waren.
	var poller *update.Poller
	if cfg.UpdateManifestURL != "" {
		poller = update.NewPoller(cfg.UpdateManifestURL, currentRev, 0, log,
			func(m *update.Manifest, raw []byte) {
				// Weiterverbreiten ins P2P-Netz (Best-effort) – auch Nodes ohne
				// Internetzugang erfahren so von der neuen Version.
				if err := node.Publish(ctx, p2p.TopicUpdate, raw); err != nil {
					log.Warn("Update: P2P-Weiterverbreitung fehlgeschlagen", zap.Error(err))
				} else {
					log.Info("Update: per P2P weiterverbreitet", zap.String("version", m.Version))
				}
				offerUpdate(m)
			})
		go poller.Run(ctx)
	}

	api.DiagnosePhase("Update-Prüfung") // R982
	// -------------------------------------------------------------------------
	//  LLM-Analyzer (optional)
	// -------------------------------------------------------------------------
	var analyzer *llm.Analyzer
	if cfg.LLMEnabled {
		analyzer = llm.New(cfg.LLMURL, cfg.LLMModel, cfg.LLMTextModel, log)
		analyzer.Configure(cfg.LLMVision, cfg.LLMKeepAlive)

		// R873: Ollama darf SPÄTER kommen – ein PC im Heimnetz wacht vielleicht
		// erst auf, oder Ollama startet nach dem Pi. Vorher reichte EIN
		// fehlgeschlagener Versuch beim Start, um die KI bis zum nächsten
		// Neustart abzuschalten. Jetzt: weiter versuchen, alle 30 s.
		go func() {
			for versuch := 0; ; versuch++ {
				pingCtx, pingCancel := context.WithTimeout(ctx, 5*time.Second)
				err := analyzer.Ping(pingCtx)
				pingCancel()
				if err == nil {
					log.Info("Ollama reachable", zap.String("model", cfg.LLMModel), zap.String("url", cfg.LLMURL))
					pullCtx, pullCancel := context.WithTimeout(context.Background(), 30*time.Minute)
					if err := analyzer.EnsureModel(pullCtx); err != nil {
						log.Warn("Model pull incomplete", zap.Error(err))
					}
					pullCancel()
					return
				}
				if versuch == 0 {
					log.Warn("Ollama noch nicht erreichbar – versuche alle 30 s weiter", zap.String("url", cfg.LLMURL), zap.Error(err))
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(30 * time.Second):
				}
			}
		}()
	}

	api.DiagnosePhase("KI") // R982
	// -------------------------------------------------------------------------
	//  Smartmeter-Reader (optional)
	// -------------------------------------------------------------------------
	var meterTokens <-chan meter.Token

	// R830: Verweis auf den Datei-Speicher für die Zähler-Wurzel. Der Speicher
	// entsteht erst nach dem Zählerleser; bis dahin liefert die Wurzel nil.
	var zaehlerWurzelFS atomic.Pointer[filestore.FileStore]
	if cfg.MeterProtocol != "" {
		meterCfg := meter.Config{
			Protocol:     cfg.MeterProtocol,
			SerialPort:   cfg.MeterPort,
			BaudRate:     cfg.MeterBaudRate,
			DataBits:     cfg.MeterDataBits,
			StopBits:     cfg.MeterStopBits,
			Parity:       cfg.MeterParity,
			HTTPURL:      cfg.MeterHTTPURL,
			MeterID:      cfg.MeterID,
			Lat:          cfg.MeterLat,
			Lon:          cfg.MeterLon,
			GeneratorLat: cfg.MeterGenLat,
			GeneratorLon: cfg.MeterGenLon,
			SigningKeyHex: cfg.MeterSignKey,
			Interval:     time.Second,
			// R830: Geräteschlüssel aus den Seed-Wörtern des Nodes und der
			// Zählernummer – keine Schlüsseldatei. Der Datei-Speicher entsteht
			// erst weiter unten; zaehlerWurzelFS wird dort gefüllt.
			GeraetWurzel: func() []byte {
				fsz := zaehlerWurzelFS.Load()
				if fsz == nil {
					return nil
				}
				k, _ := fsz.ConsensusSigner()
				if k == nil {
					return nil
				}
				return crypto.FromECDSA(k)
			},
		}

		reader, err := meter.NewReader(meterCfg, log)
		if err != nil {
			log.Warn("Meter reader init failed – meter disabled", zap.Error(err))
		} else {
			tokens, err := reader.Run(ctx)
			if err != nil {
				log.Warn("Meter reader start failed", zap.Error(err))
			} else {
				meterTokens = tokens
				// R838: Schnittstelle/Baud nur bei Lesekopf am Pi – bei HA, HTTP oder
				// Test wären sie irreführend.
				felder := []zap.Field{zap.String("protocol", cfg.MeterProtocol)}
				if cfg.MeterProtocol == "sml" || cfg.MeterProtocol == "d0" {
					felder = append(felder, zap.String("port", cfg.MeterPort),
						zap.Int("baud", cfg.MeterBaudRate), zap.String("parity", cfg.MeterParity))
				}
				if cfg.MeterID != "" {
					felder = append(felder, zap.String("meterID", cfg.MeterID))
				}
				log.Info("Meter reader started", felder...)

				// Token → Storage + P2P-Publish im Hintergrund
				go func() {
					// R828: Sekundenwerte NICHT mehr ins Netz. Lokal wird die erste
					// Ablesung jeder Minute gespeichert; Zertifizierer und
					// Live-Anzeige bekommen jede (siehe api/ablesung.go).
					for tok := range tokens {
						api.AblesungSpeichern(store, tok)
					}
				}()
			}
		}
	} else {
		log.Info("No meter protocol configured – meter disabled")
	}

	// -------------------------------------------------------------------------
	//  FND-Client (Blockchain, optional)
	// -------------------------------------------------------------------------
	// -------------------------------------------------------------------------
	//  FND Shop (SOL → FND, optional)
	// -------------------------------------------------------------------------
	api.DiagnosePhase("Zähler") // R982
	filestore.Zeitmarke = api.DiagnosePhase // R984
	// -------------------------------------------------------------------------
	//  Dezentrales Filesharing (optional)
	// -------------------------------------------------------------------------
	var fs *filestore.FileStore
	// R784: Der Dateispeicher startet IMMER – auch ohne Speicherangebot.
	//
	// Bisher hing er an StorageOfferGB > 0. Das verknüpft zwei Dinge, die
	// nichts miteinander zu tun haben:
	//
	//   Angebot  = wie viel Platz ich ANDEREN zur Verfügung stelle
	//   Speicher = ob ich MEINE eigenen Dateien lesen und freigeben kann
	//
	// Auf einem Pi mit kleiner Karte war das Angebot null, und damit fiel der
	// Zugriff auf die eigenen Dateien und sämtliche Netzfreigaben aus – im
	// Browser sichtbar nur als 503. Genau das habe ich in R782 und R783 an
	// zwei falschen Stellen zu beheben versucht.
	//
	// Ohne Angebot bedeutet jetzt: keine Reservierung, nichts für andere
	// speichern, alles Eigene normal nutzbar.
	{
		// Storage-Verzeichnis anlegen bevor wir den Speicher prüfen
		// (statfs schlägt sonst auf nicht-existentem Pfad fehl).
		// R783: KEIN log.Fatal mehr. Beides beendete bisher den GANZEN Node –
		// wegen einer Nebensache. Ein Node ohne Dateispeicher ist immer noch
		// ein Node: Chain, Marktplatz, Messenger und Fahrten laufen weiter.
		//
		// Statt abzubrechen: ausweichen, verkleinern, und im Zweifel ohne
		// Angebot starten. Der Dateispeicher selbst regelt das seit R782.
		if err := os.MkdirAll(cfg.StorageDir, 0750); err != nil {
			ersatz := filepath.Join(cfg.DataDir, "storage")
			log.Warn("Storage-Verzeichnis nicht anlegbar – weiche aus",
				zap.String("dir", cfg.StorageDir), zap.String("ersatz", ersatz),
				zap.Error(err))
			if err2 := os.MkdirAll(ersatz, 0750); err2 != nil {
				log.Error("Auch das Ersatzverzeichnis nicht anlegbar – Filesharing aus",
					zap.Error(err2))
				cfg.StorageOfferGB = 0
			} else {
				cfg.StorageDir = ersatz
			}
		}
		// Reicht der Platz nicht fürs Angebot, wird das Angebot kleiner – der
		// Node startet trotzdem.
		if cfg.StorageOfferGB > 0 {
			if err := filestore.CheckDiskSpace(cfg.StorageDir, cfg.StorageOfferGB); err != nil {
				log.Warn("Nicht genug Speicher für das eingestellte Angebot – "+
					"senke auf 1 GB; eigene Dateien und Freigaben bleiben nutzbar",
					zap.Int64("offerGB", cfg.StorageOfferGB), zap.Error(err))
				cfg.StorageOfferGB = 1
				if cfg.StorageAllocGB > 5 {
					cfg.StorageAllocGB = 5
				}
			}
		}
		fsCfg := filestore.Config{
			DataDir: cfg.StorageDir,
			OfferGB: cfg.StorageOfferGB,
			AllocGB: cfg.StorageAllocGB, // ≥ 5 × OfferGB (durch config.Validate erzwungen)
			PeerID:  node.ID().String(),
			// Quittungs-Identität (Phase 2b): signiert Verdienst-Nachweise.
			WalletPrivKey: cfg.WalletPrivKey,
			RewardAddr:    cfg.StorageRewardAddr,
			// Node-Schlüssel bewusst ins stabile DataDir (nicht ins Chunk-Verzeichnis),
			// damit die Wallet auch bei Storage-Umzug/Löschung erhalten bleibt.
			KeyDir: cfg.DataDir,
			SeedPassword: cfg.SeedPassword,
		}
		// filestore.P2PAdapter wird durch p2p.Node implementiert
		// (Typ-Assertion nötig da filestore eigenes Interface hat)
		fs, err = filestore.New(fsCfg, &filestoreP2PAdapter{node}, log)
		if err != nil {
			log.Warn("FileStore Init fehlgeschlagen – Filesharing deaktiviert", zap.Error(err))
			api.FileStoreError = "Dateispeicher konnte nicht gestartet werden: " + err.Error()
			fs = nil
		} else {
			go fs.RunReplicationManager(ctx)
			// Speicher-Vergütung läuft nativ über TxStorageReward auf der Fundus-Chain
			// (kein externer Chain-Client mehr nötig).
			go func() {
				// Persönlichen Index laden – ermöglicht Wiederherstellung auf neuem Pi
				seedWords := loadSeedWords(cfg)
				if len(seedWords) > 0 {
					if err := fs.WithIndex(ctx, seedWords); err != nil {
						log.Warn("Persönlicher Index nicht ladbar", zap.Error(err))
					}
					for i := range seedWords { seedWords[i] = "" } // RAM bereinigen
				}
			}()
			go func() {
				if e := fs.PublishOffer(ctx); e != nil {
					log.Warn("FileStore Offer publish", zap.Error(e))
				}
			}()
			log.Info("FileStore bereit",
				zap.Int64("offerGB", cfg.StorageOfferGB),
				zap.String("dir",    cfg.StorageDir),
			)
		}
		if fs != nil {
			zaehlerWurzelFS.Store(fs) // R830
		}

	}
	// R784: Der frühere else-Zweig („Filesharing deaktiviert") ist entfallen –
	// es gibt keinen Fall mehr, in dem der Dateispeicher gar nicht startet.
	if cfg.StorageOfferGB == 0 {
		log.Info("Kein Speicherangebot an andere – eigene Dateien und Freigaben laufen normal")
	}

	api.DiagnosePhase("Dateispeicher") // R982
	// -------------------------------------------------------------------------
	//  Topologie-Manager
	// -------------------------------------------------------------------------
	topoProfile := &topology.NodeProfile{
		PeerID:            node.ID().String(),
		Type:              topology.NodeType(cfg.NodeType),
		Voltage:           topology.VoltageLevel(cfg.VoltageLevel),
		Lat:               cfg.NodeLat,
		Lon:               cfg.NodeLon,
		ParentSubstationID: cfg.ParentSubstation,
		TransitFeePercent: cfg.TransitFeePercent,
	}
	topoMgr := topology.New(topoProfile, &topologyP2PAdapter{node}, cfg.GMapsAPIKey, log)
	go topoMgr.Run(ctx)

	// ── Eigene Fundus-Chain (Phase 2: Single-Producer, Multi-Node-Sync) ──────────────────────────
	var chainBC *chain.Blockchain
	var mempool *chain.Mempool
	{
		// Single Source of Truth: kanonische Adresse, env nur optionaler Spiegel.
		feeCollector, ok := chain.AddressFromHex(cfg.EffectiveFeeCollector())
		if !ok {
			log.Warn("Chain: ungültige Fee-Collector-Adresse, Chain wird NICHT gestartet",
				zap.String("fee_collector", cfg.EffectiveFeeCollector()))
		} else {
			// PoA-Konsens: Proposer ist die NODE-Adresse (nicht der Fee-Collector),
			// damit die Round-Robin-Rotation über die Validatoren funktioniert und
			// dieser Node seine eigenen Blöcke signieren kann.
			// Proposer-Identität dieses Nodes. NUR gültig, wenn ein Signier-
			// Schlüssel geladen ist (entsperrte Node-Wallet). Ohne Schlüssel kann
			// dieser Node keine Blöcke signieren und darf NICHT Proposer sein —
			// er läuft dann als reiner Sync-/Lese-Node. Früher fiel proposer hier
			// auf den Fee-Collector zurück; das war falsch, weil der Node dann
			// scheinbar als Fee-Collector produzieren sollte, aber dessen Schlüssel
			// nicht hat → die Chain blieb bei der ersten Höhe stehen.
			var proposer chain.Address
			var proposerValid bool
			var consensusKey *ecdsa.PrivateKey
			if fs != nil {
				if k, addrHex := fs.ConsensusSigner(); k != nil {
					if a, ok := chain.AddressFromHex(addrHex); ok {
						proposer = a
						consensusKey = k
						proposerValid = true
					}
				}
			} else {
				// Filesharing ist aus, es gibt keinen FileStore — aber der Node
				// braucht trotzdem eine Identität, um staken/produzieren zu können.
				// Node-Wallet UNABHÄNGIG vom FileStore laden/erzeugen (entkoppelt).
				walletDir := filepath.Join(cfg.DataDir)
				if info, err := filestore.LoadOrCreateNodeWallet(walletDir); err == nil && info.Key != nil {
					proposer = chain.PubkeyToAddress(&info.Key.PublicKey)
					consensusKey = info.Key
					proposerValid = true
					if info.Created {
						log.Info("Node-Wallet (ohne Filesharing): neu erzeugt",
							zap.String("address", info.Address),
							zap.String("hinweis", "Seed-Wörter sichern!"))
					} else {
						log.Info("Node-Wallet (ohne Filesharing): geladen",
							zap.String("address", info.Address))
					}
				} else if err != nil {
					log.Warn("Node-Wallet (ohne Filesharing) konnte nicht geladen werden", zap.Error(err))
				}
			}
			if !proposerValid {
				log.Warn("Konsens: kein Signier-Schlüssel (Node-Wallet gesperrt oder nicht geladen) — dieser Node produziert KEINE Blöcke, läuft als Sync-/Lese-Node. Wallet entsperren (FUNDUS_SEED_PASSWORD oder über die Weboberfläche), dann Node neu starten.")
			}
			chainDir := filepath.Join(cfg.DataDir, "chain")
			genesisPath := filepath.Join(chainDir, "genesis.json")

			// Ausstehende Chain-Verschiebung ausführen, BEVOR die Chain geöffnet
			// wird (DB darf nicht in Benutzung sein). Die Datei chain-move.pending
			// enthält den Ziel-Laufwerkspfad; sie wird vom Admin-Endpunkt gesetzt.
			pendingMove := filepath.Join(cfg.DataDir, "chain-move.pending")
			if target, rerr := os.ReadFile(pendingMove); rerr == nil {
				tgt := strings.TrimSpace(string(target))
				os.Remove(pendingMove) // nur einmal versuchen
				if tgt != "" {
					log.Info("Chain-Verschiebung angefordert", zap.String("ziel", tgt))
					dest, merr := chain.MoveChain(chainDir, tgt, func(f string, a ...interface{}) {
						log.Info("Chain-Move: " + fmt.Sprintf(f, a...))
					})
					if merr != nil {
						log.Error("Chain-Verschiebung fehlgeschlagen — Chain bleibt am alten Ort", zap.Error(merr))
					} else {
						log.Info("Chain erfolgreich verschoben", zap.String("ziel", dest))
					}
				}
			}

			// Genesis bevorzugt aus mitgelieferter Datei laden (der Fee-Collector
			// steckt dann IM Genesis und ist über dessen Hash verifizierbar).
			// Fehlt die Datei (Erststart/Übergang), aus der Config erzeugen und
			// als genesis.json ablegen — danach ist sie das Artefakt.
			var genesis *chain.Block
			if g, err := chain.LoadGenesisFile(genesisPath); err == nil {
				genesis = g
				log.Info("Genesis aus Datei geladen", zap.String("path", genesisPath))
			} else {
				// DETERMINISTISCH erzeugen (fester Timestamp + Supply): jeder Node
				// mit demselben Fee-Collector erhält denselben Genesis-Hash, sodass
				// sich Node 2..N auf dieselbe Chain synchronisieren können.
				g, _ := chain.CanonicalGenesis(feeCollector)
				genesis = g
				if err := os.MkdirAll(chainDir, 0o755); err == nil {
					if h, werr := chain.WriteGenesisFile(genesisPath, genesis); werr == nil {
						log.Info("Genesis deterministisch erzeugt und abgelegt",
							zap.String("path", genesisPath),
							zap.String("genesis_hash", hex.EncodeToString(h[:])))
					}
				}
			}

			// expectedGenesisHash: in einer späteren Phase aus einer extern
			// verankerten Quelle (signiert/veröffentlicht). Phase 2: leer (0) =
			// keine externe Verankerung, nur Selbst-Konsistenz.
			// R792: Abgelehnte Transaktionen mit GRUND protokollieren. Ohne das
			// stand nur "alle abgelehnt" im Protokoll, und welche Transaktion woran
			// scheiterte, ließ sich nicht sagen.
			chain.TxAbgelehnt = func(tx *chain.Transaction, err error) {
				h := tx.Hash()
				log.Warn("Transaktion abgelehnt",
					zap.String("grund", err.Error()),
					zap.String("typ", fmt.Sprintf("0x%02x", uint8(tx.Type))),
					zap.String("von", tx.From.Hex()),
					zap.Uint64("nonce", tx.Nonce),
					zap.String("tx", hex.EncodeToString(h[:8])+"…"))
			}
			var expected [32]byte
			api.DiagnosePhase("Vorbereitung der Chain") // R982
			if a, ok := chain.AddressFromHex(cfg.ShopBridgeAuthority); ok {
				chain.StartBruecke = a // R989: vor dem Nachrechnen
			}
			chain.LadeFortschritt = func(block, ziel uint64) { // R993
				log.Info("Chain wird neu aufgebaut – der Node antwortet erst danach", zap.Uint64("block", block), zap.Uint64("von", ziel))
			}
			bc, err := chain.NewBlockchain(chainDir, proposer, genesis, expected)
			api.DiagnosePhase("Chain laden") // R982
			if err != nil {
				log.Error("Chain-Initialisierung fehlgeschlagen", zap.Error(err))
				// Automatische Selbstheilung bei Inkompatibilität: Ein State-Root-
				// oder Replay-Fehler bedeutet meist, dass gespeicherte Blöcke mit
				// einer älteren State-/Root-Version erzeugt wurden (z.B. nach einem
				// Format-Update). Statt den Node ohne Chain laufen zu lassen, die
				// Block-Historie zurücksetzen (Genesis BLEIBT) und einmalig neu
				// starten. Für ein Testnetz ohne echte Werte ist das der richtige
				// Kompromiss; produktiv käme hier eine echte Migration hin.
				if isReplayIncompatibility(err) && cfg.ChainAutoReset {
					// NUR Testnetz (FUNDUS_CHAIN_AUTO_RESET=true): neu starten, die
					// alte Chain aber SICHERN statt löschen.
					backup := chainDir + ".reset-" + time.Now().Format("20060102-150405")
					if rerr := os.Rename(chainDir, backup); rerr != nil {
						log.Error("Chain-Reset: alte Chain konnte nicht gesichert werden – kein Reset", zap.Error(rerr))
						api.ChainInitError = "Chain-Format inkompatibel; Sicherung der alten Chain fehlgeschlagen: " + rerr.Error()
					} else {
						log.Warn("Chain inkompatibel – Testnetz-Reset (FUNDUS_CHAIN_AUTO_RESET=true), alte Chain gesichert",
							zap.String("grund", err.Error()), zap.String("sicherung", backup))
						freshGen, _ := chain.CanonicalGenesis(feeCollector)
						if merr := os.MkdirAll(chainDir, 0o755); merr == nil {
							_, _ = chain.WriteGenesisFile(genesisPath, freshGen)
						}
						if bc2, err2 := chain.NewBlockchain(chainDir, proposer, freshGen, expected); err2 == nil {
							bc = bc2
							genesis = freshGen
							err = nil
							log.Info("Chain nach Reset neu initialisiert (Höhe 0)")
						} else {
							log.Error("Chain-Reset fehlgeschlagen", zap.Error(err2))
						}
					}
				} else if isReplayIncompatibility(err) {
					// STANDARD: nie automatisch zurücksetzen. Die Chain enthält echte
					// Guthaben – ein Reset würde sie vernichten. Daten bleiben
					// unangetastet; der Node läuft ohne Chain, bis migriert (oder
					// das passende Programm eingespielt) wird.
					api.ChainInitError = "Chain-Format passt nicht zu diesem Programm – Chain-Daten sind UNVERÄNDERT, Guthaben bleiben erhalten. " +
						"Lösung: Migration bzw. das passende Programm einspielen. Nur für ein Testnetz: FUNDUS_CHAIN_AUTO_RESET=true " +
						"oder 'fundus-node --reset-chain' (sichert die alte Chain). Grund: " + err.Error()
					log.Error("Chain NICHT gestartet – Format inkompatibel, Daten unverändert (kein automatischer Reset)",
						zap.Error(err), zap.String("chain_dir", chainDir))
				} else {
					api.ChainInitError = "Chain-Initialisierung fehlgeschlagen: " + err.Error()
				}
			}
			if err == nil && bc != nil {
				chainBC = bc
				mempool = chain.NewMempool(10000)
				gh := chain.GenesisHash(genesis)

				// ── PoA-Konsens aktivieren ───────────────────────────────────
				// Validator-Set = die tatsächlich PRODUZIERENDEN Nodes (FUNDUS_VALIDATORS).
				// Der Fee-Collector ist Signatur-AUTORITÄT (Genesis, Fee-Struktur),
				// aber KEIN Proposer — kein laufender Node hält seinen Schlüssel.
				// Stünde er in der Rotation, bekäme er Proposer-Runden zugewiesen,
				// die niemand bauen kann → die Chain bliebe bei dieser Höhe stehen
				// (genau der Fehler "nicht dein Zug, Proposer ist 0xea55…").
				// Alle Nodes müssen dieselbe Liste konfiguriert haben, damit die
				// Rundenzuordnung übereinstimmt.
				// Seit R477: Validator-Set deterministisch = Gründer (fest
				// eincompiliert) ∪ Produzenten der letzten Blöcke ∪ aktive Staker.
				// FUNDUS_VALIDATORS und von Peers Gelerntes zählen NICHT mehr – sie
				// sind pro Node verschieden, die Sets wichen ab, und die Chain
				// zerfiel (5 Pis, 4 Chains). Ebenso entfällt der "Solo-Start"
				// (Node ohne Liste = eigener Einzel-Validator = eigene Chain).
				if len(cfg.Validators) > 0 {
					log.Warn("FUNDUS_VALIDATORS wird seit R477 ignoriert: Validatoren = Gründer (im Programm) + Stake. "+
						"Weitere Nodes werden per Stake (Wallet-Seite, 10 FND auf der Node-Wallet) Validator.",
						zap.Strings("ignoriert", cfg.Validators))
				}
				if vs, verr := chain.FoundingValidatorSet(); verr == nil {
					bc.SetConsensus(vs, consensusKey)
					// R957: ML-DSA-Schlüssel dieses Nodes – zweite Unterschrift
					// unter Blöcken und Node-Transaktionen ab Block 1.000.000.
					if consensusKey != nil {
						if seed, ausDatei, perr := filestore.LoadOrCreateNodePQSeed(cfg.DataDir); perr != nil {
							log.Error("ML-DSA-Schlüssel des Nodes nicht verfügbar – ab der Umstellung kann dieser Node keine Blöcke mehr signieren", zap.Error(perr))
						} else if pk, kerr := chain.NewPQKey(seed); kerr == nil {
							bc.SetPQSignKey(pk)
							api.SetNodePQ(consensusKey, seed)
							log.Info("ML-DSA-Schlüssel des Nodes bereit (Hybrid-Unterschrift ab Block "+fmt.Sprint(chain.PQActivationHeight)+")",
								zap.Bool("aus_node_pq", ausDatei),
								zap.String("hinweis", "node.pq im Datenordner mitsichern"))
						}
					}
					self, canSign, inSet := bc.ConsensusSelf()
					log.Info("PoA-Konsens aktiv (deterministisch: Gründer + Historie + Stake)",
						zap.Int("validators", len(bc.ValidatorAddrs())),
						zap.Bool("dieser_node_ist_validator", canSign && inSet),
						zap.String("eigene_validator_adresse", self))
					if canSign && !inSet {
						log.Info("Dieser Node ist (noch) kein Validator. Validator wird er per Stake: "+
							"mind. 10 FND auf seine Node-Wallet überweisen und auf der Wallet-Seite staken.",
							zap.String("node_wallet", self))
					}
					// Produktions-Loop für JEDEN Node mit Schlüssel: er prüft je
					// Runde, ob er dran ist. Früher nur bei Validatoren zum
					// Startzeitpunkt – wer später per Stake beitrat, baute bis zum
					// nächsten Neustart keinen Block.
					if canSign {
						api.ProducerRunning.Store(true)
						astwechselMerker = filepath.Join(cfg.DataDir, "astwechsel.pending") // R983
						go runBlockProductionLoop(ctx, bc, mempool, node, log)
					}
				} else {
					log.Warn("Konsens: Gründer-Set ungültig — Chain läuft ohne PoA", zap.Error(verr))
				}

				// R704: Dazusagen, ob die Abkürzung über ein Zustandsabbild
				// gegriffen hat. Ohne diese Zeile sieht man nicht, warum der
				// Start schnell oder langsam war.
				log.Info("Chain-Zustand hergestellt", zap.String("weg", bc.SnapshotInfo()))
				log.Info("Fundus-Chain aktiv (PoA-Konsens: Multi-Node mit Round-Robin-Produktion)",
					zap.Uint64("height", bc.Height()),
					zap.String("fee_collector", feeCollector.Hex()),
					zap.String("genesis_hash", hex.EncodeToString(gh[:])))
				// Chain an P2P anbinden: Aufhol-Sync beim Peer-Connect + Live-Block-Topic.
				node.AttachChain(ctx, bc)
				// R990: alte Blöcke ohne ML-DSA-Unterschrift ablegen (Gründer behalten alles).
				log.Info("Chain-Ablage", zap.Bool("voller_bestand", bc.ArchivNode()), zap.Uint64("voll_ab", bc.VollAb()))
				go bc.SchlankHalten(ctx, func(fehler string, vollAb uint64, n int) {
					if fehler != "" {
						log.Warn("Chain-Ablage: abgebrochen", zap.String("grund", fehler))
						return
					}
					log.Info("Chain-Ablage: alte Blöcke schlank abgelegt", zap.Int("bloecke", n), zap.Uint64("voll_ab", vollAb))
				})
				// Astwahl: Liegt dieser Node auf dem verlierenden Ast einer Abzweigung,
				// Chain GESICHERT beiseitelegen und mit Fehlercode beenden – systemd
				// startet neu (Restart=on-failure), die Sync-Sperre übernimmt den
				// gültigen Ast, bevor wieder gebaut wird.
				forkChainDir := chainDir
				p2p.SetForkLoseHandler(func(reason string, ancestor uint64) {
					// Bevorzugt: nur bis zum gemeinsamen Vorfahren zurückbauen –
					// der gemeinsame Teil bleibt, nachgeladen wird nur der Rest.
					if txs := bc.TransaktionenAb(ancestor); len(txs) > 0 { // R996: nichts still verwerfen
						datei := filepath.Join(cfg.DataDir, "verworfene-tx-"+time.Now().Format("20060102-150405")+".json")
						if b, err := json.Marshal(txs); err == nil && os.WriteFile(datei, b, 0o600) == nil {
							log.Warn("Chain: Transaktionen des verworfenen Astes abgelegt", zap.Int("anzahl", len(txs)), zap.String("datei", datei))
						}
					}
					if err := bc.RewindTo(ancestor); err == nil {
						log.Warn("Chain: Astwechsel – Rückbau bis zum gemeinsamen Vorfahren, Neustart", zap.String("grund", reason), zap.Uint64("vorfahr", ancestor))
						astwechselVermerken(cfg.DataDir, reason) // R983
						os.Exit(3)
					} else {
						log.Warn("Chain: Rückbau nicht möglich – sichere ganze Chain", zap.Error(err))
					}
					backup := forkChainDir + ".fork-" + time.Now().Format("20060102-150405")
					log.Warn("Chain: Astwechsel – sichere eigene Chain und starte neu", zap.String("grund", reason), zap.String("sicherung", backup))
					if err := os.Rename(forkChainDir, backup); err != nil {
						log.Error("Chain: Sichern für Astwechsel fehlgeschlagen – kein Wechsel", zap.Error(err))
						return
					}
					astwechselVermerken(cfg.DataDir, reason) // R983
					os.Exit(3)
				})
			}
		}
	}

	srv := api.NewServer(cfg, node, store, analyzer, meterTokens, log, Version)
	// Helper-Version im Hintergrund abfragen (nie im Anfragepfad: der Helper
	// arbeitet seriell und wäre während einer Installation minutenlang belegt).
	var helperVer atomic.Value
	helperVer.Store("")
	refreshHelperVer := func() {
		if !helperproto.Available() {
			helperVer.Store("nicht erreichbar")
			return
		}
		resp, err := helperproto.Do(helperproto.Request{Action: helperproto.ActionPing})
		switch {
		case err != nil:
			helperVer.Store("nicht erreichbar")
		case resp.Version == "":
			helperVer.Store("alt") // Helper vor R443 meldet keine Version
		default:
			helperVer.Store(resp.Version)
		}
	}
	go func() {
		refreshHelperVer()
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				refreshHelperVer()
			}
		}
	}()

	// Software-Update aus den Einstellungen heraus (prüfen / installieren).
	srv.WithUpdateControl(&api.UpdateControl{
		HelperVersion: func() string { v, _ := helperVer.Load().(string); return v },
		Current: currentRev,
		Source:  cfg.UpdateManifestURL,
		Auto:     cfg.UpdateAuto,
		AutoFn:   autoAktiv,              // R664: aktueller Stand, auch nach Umschalten
		AutoFest: cfg.UpdateAuto,          // per Umgebungsvariable vorgegeben – nicht abschaltbar
		AutoPfad: autoDateiPfad,
		Pending: pendingUpdate.Get,
		Check: func() {
			if poller != nil {
				poller.CheckNow(ctx)
			}
		},
		Info: func() update.PollInfo {
			if poller == nil {
				return update.PollInfo{}
			}
			return poller.Info()
		},
		Apply: func(m *update.Manifest) error {
			return applyViaHelper(m) // blockiert (Minuten); die API ruft das asynchron auf
		},
	})
	srv.WithTopology(topoMgr)
	if chainBC != nil {
		srv.WithChain(chainBC, mempool)
		// Bridge-Autorität (ÖFFENTLICHE Adresse) auf JEDEM Node setzen — auch
		// ohne eigenen Shop. Nur so erkennen alle Nodes dieselben SOL-Credits als
		// gültig und die Chain bleibt konsistent. Enthält kein Geheimnis.
		if cfg.ShopBridgeAuthority != "" {
			if addr, ok := chain.AddressFromHex(cfg.ShopBridgeAuthority); ok {
				chainBC.SetBridgeAuthority(addr)
				log.Info("SOL-Brücken-Autorität gesetzt", zap.String("address", addr.Hex()))
			} else {
				log.Warn("FUNDUS_SHOP_BRIDGE_AUTHORITY ungültig — SOL-Credits werden abgelehnt",
					zap.String("value", cfg.ShopBridgeAuthority))
			}
		}
	}
	if fs != nil {
		srv.WithFileStore(fs)
		// ShareManager mit P2P-Adapter erstellen, damit lokale Verzeichnis-
		// Freigaben per DHT an andere Nodes propagiert werden. Ohne Adapter
		// blieben Freigaben lokal unsichtbar fürs Netz.
		shareDir := filepath.Join(cfg.DataDir, "shares")
		if sm, serr := filestore.NewShareManager(shareDir, node.ID().String(), &filestoreP2PAdapter{node}, log); serr == nil {
			srv.WithShareManager(sm)
			go sm.Run(context.Background()) // startet DHT-Publish + Discovery
		} else {
			log.Warn("ShareManager Init fehlgeschlagen", zap.Error(serr))
		}
	}
	// Orderbuch (dezentrale FND/SOL-Orders) mit demselben P2P-Adapter.
	srv.WithOrderBook(&filestoreP2PAdapter{node})

	if cfg.ShopEnabled && cfg.ShopReceiveAddr != "" {
		priceFeedCfg := shop.PriceFeedConfig{
			CacheTTL:    30 * time.Second,
			SlippageBPS: cfg.ShopSlippageBPS,
			OfferTTL:    time.Duration(cfg.ShopOfferTTLSec) * time.Second,
			HTTPTimeout: 5 * time.Second,
		}
		priceFeed := shop.NewPriceFeed(priceFeedCfg, log)

		watchCfg := shop.WatcherConfig{
			RPCURL:         api.FirstSolRPC(cfg.ShopSolanaRPC), // Liste erlaubt: erster Eintrag
			ReceiveAddress: cfg.ShopReceiveAddr,
			PollInterval:   3 * time.Second,
			PaymentTimeout: 10 * time.Minute,
			HTTPTimeout:    5 * time.Second,
		}
		// Minter wählen: bevorzugt die NATIVE Chain (SOL→FND als On-Chain-
		// TxSolCredit). Der Brücken-Operator nutzt einen EIGENEN, vom Node-/
		// FeeCollector-Key GETRENNTEN Bridge-Schlüssel (ShopBridgePrivKey). Nur
		// dieser signiert Gutschriften — User bekommen ihn nie. Fällt der Bridge-
		// Der Shop nutzt ausschließlich den nativen Minter (Fundus-Chain). Ohne
		// konfigurierten Bridge-Schlüssel bleibt shopMinter nil → Shop inaktiv.
		var shopMinter shop.Minter
		if chainBC != nil && mempool != nil && cfg.ShopBridgePrivKey != "" {
			if key, err := crypto.HexToECDSA(strings.TrimPrefix(cfg.ShopBridgePrivKey, "0x")); err == nil {
				bridgeAddr := chain.PubkeyToAddress(&key.PublicKey)
				// Konsistenzprüfung: Die Adresse des privaten Bridge-Schlüssels MUSS
				// zur öffentlich konfigurierten Bridge-Autorität passen. Sonst würde
				// der Betreiber Credits signieren, die alle anderen Nodes ablehnen.
				if cfg.ShopBridgeAuthority != "" {
					if pubAddr, ok := chain.AddressFromHex(cfg.ShopBridgeAuthority); !ok || pubAddr != bridgeAddr {
						log.Fatal("SICHERHEITSWARNUNG: Bridge-Schlüssel passt nicht zu FUNDUS_SHOP_BRIDGE_AUTHORITY",
							zap.String("key_address", bridgeAddr.Hex()),
							zap.String("configured_authority", cfg.ShopBridgeAuthority),
							zap.String("hint", "Entweder den Key oder die Autoritäts-Adresse korrigieren"))
					}
				}
				shopMinter = api.NewNativeSolMinter(chainBC, mempool, key, log)
				log.Info("SOL→FND-Brücke nutzt native Chain (eigener Bridge-Schlüssel)",
					zap.String("bridge_authority", bridgeAddr.Hex()))
			} else {
				log.Warn("Bridge-Schlüssel ungültig — SOL→FND-Brücke bleibt inaktiv", zap.Error(err))
			}
		}
		if shopMinter == nil {
			// ANZEIGE-MODUS: kein Bridge-Schlüssel → dieser Node verarbeitet nicht,
			// zeigt aber die Kaufseite (QR-Code, Preise, gemeinsame Empfangsadresse).
			// Der eine Shop-Node mit Schlüssel, der dieselbe Wallet überwacht, macht
			// die Gutschrift. Die Solana-Transaktion ist die Beauftragung.
			srv.WithShop(nil, priceFeed, cfg.ShopReceiveAddr)
			log.Info("FND shop im ANZEIGE-MODUS (kein Bridge-Schlüssel — Zahlungen verarbeitet der Shop-Node mit Schlüssel)",
				zap.String("solAddress", cfg.ShopReceiveAddr))
		} else {
			watcher := shop.NewSolWatcher(watchCfg, priceFeed, shopMinter, log)
			go watcher.Run(ctx)

			srv.WithShop(watcher, priceFeed, cfg.ShopReceiveAddr)
			log.Info("FND shop enabled (VOLL-MODUS: überwacht Wallet + schreibt FND gut)",
				zap.String("solAddress", cfg.ShopReceiveAddr),
				zap.Int("slippageBPS", cfg.ShopSlippageBPS),
			)
		}
	} else {
		log.Info("FND shop disabled (set FUNDUS_SHOP_ENABLED=true and FUNDUS_SHOP_RECEIVE_ADDR)")
	}

	api.DiagnosePhase("Dienste nach der Chain") // R982
	// -------------------------------------------------------------------------
	//  REST-API
	// -------------------------------------------------------------------------
	go func() {
		if err := srv.Run(); err != nil {
			log.Error("API server error", zap.Error(err))
			cancel()
		}
	}()
	log.Info("API server listening", zap.Int("port", cfg.Port))

	// -------------------------------------------------------------------------
	//  Warten auf Shutdown
	// -------------------------------------------------------------------------
	<-ctx.Done()
	log.Info("Shutdown signal – cleaning up…")

	shutdownCtx, shutdownCancel := context.WithTimeout(
		context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Warn("API shutdown error", zap.Error(err))
	}

	// Chain-Store schließen → gibt den bbolt-Datei-Lock frei, damit ein Neustart
	// die DB sofort wieder öffnen kann (sonst wartet er auf den Lock).
	if chainBC != nil {
		if err := chainBC.Close(); err != nil {
			log.Warn("Chain-Store schließen", zap.Error(err))
		}
	}

	log.Info("Fundus node stopped cleanly")
	// R868: Neustart aus der Oberfläche – Exitcode ≠ 0, damit systemd
	// (Restart=on-failure) den Node wieder startet.
	if api.NeustartGewuenscht.Load() {
		log.Info("Neustart angefordert – systemd startet den Node neu")
		os.Exit(75)
	}
}

// tokenToRecord wandelt einen Meter-Token in einen speicherbaren Record um.
func tokenToRecord(tok meter.Token, ownerID string) *storage.Record {
	return &storage.Record{
		ID:        fmt.Sprintf("%d", tok.Timestamp.UnixNano()),
		Type:      storage.RecordEnergy,
		OwnerID:   ownerID,
		CreatedAt: tok.Timestamp,
		Data: map[string]any{
			"timestamp":     tok.Timestamp.UTC().Format(time.RFC3339),
			"meter_id":      tok.MeterID,
			"lat":           tok.Lat,
			"lon":           tok.Lon,
			"kwh":           tok.KWh,
			"watt_now":      tok.WattNow,
			"generator_lat": tok.GeneratorLat,
			"generator_lon": tok.GeneratorLon,
			"signature":     tok.Signature,
			// R827: ganze Wattsekunden und Ed25519-Gerätesignatur – prüfbar für jeden.
			"ws_bezug":       tok.WsBezug,
			"ws_einspeisung": tok.WsEinspeisung,
			"geraet":         tok.GeraetPub,
			"geraet_sig":     tok.GeraetSig,
		},
	}
}

// filestoreP2PAdapter verbindet filestore.P2PAdapter mit p2p.P2PNode.
type filestoreP2PAdapter struct{ n p2p.P2PNode }

// R992: Dateistücke ohne JSON. Kann der Node das nicht, meldet FrageRoh das so,
// dass der Dateispeicher den früheren Weg nimmt.
type rohNode interface {
	RegisterRoh(protocol string, h func(peerID string, kopf, rumpf []byte) ([]byte, []byte))
	FrageRoh(ctx context.Context, peerID, protocol string, kopf, rumpf []byte) ([]byte, []byte, error)
}

var _ rohNode = (*p2p.Node)(nil)

func (a *filestoreP2PAdapter) RegisterRoh(proto string, h func(string, []byte, []byte) ([]byte, []byte)) {
	if r, ok := a.n.(rohNode); ok {
		r.RegisterRoh(proto, h)
	}
}

func (a *filestoreP2PAdapter) FrageRoh(ctx context.Context, pid, proto string, kopf, rumpf []byte) ([]byte, []byte, error) {
	if r, ok := a.n.(rohNode); ok {
		return r.FrageRoh(ctx, pid, proto, kopf, rumpf)
	}
	return nil, nil, errors.New("protocols not supported")
}

func (a *filestoreP2PAdapter) ID() interface{ String() string }    { return a.n.ID() }
func (a *filestoreP2PAdapter) Peers() []interface{ String() string } {
	peers := a.n.Peers()
	out   := make([]interface{ String() string }, len(peers))
	for i, p := range peers { out[i] = p }
	return out
}
func (a *filestoreP2PAdapter) DHTput(ctx context.Context, k string, v []byte) error {
	return a.n.DHTput(ctx, k, v)
}
func (a *filestoreP2PAdapter) DHTget(ctx context.Context, k string) ([]byte, error) {
	return a.n.DHTget(ctx, k)
}
func (a *filestoreP2PAdapter) SendToPeer(ctx context.Context, pid, proto string, data []byte) error {
	return a.n.SendToPeer(ctx, pid, proto, data)
}
func (a *filestoreP2PAdapter) SendAndReceive(ctx context.Context, pid, proto string, data []byte) ([]byte, error) {
	return a.n.SendAndReceive(ctx, pid, proto, data)
}
func (a *filestoreP2PAdapter) RegisterProtocol(proto string, h func(string, []byte) []byte) {
	a.n.RegisterProtocol(proto, h)
}
func (a *filestoreP2PAdapter) SetTopicHandler(topic string, h func([]byte)) {
	a.n.SetTopicHandler(topic, h)
}
func (a *filestoreP2PAdapter) Publish(ctx context.Context, topic string, data []byte) error {
	return a.n.Publish(ctx, topic, data)
}

// loadSeedWords liest die Seed-Wörter aus der Umgebungsvariable FUNDUS_SEED_WORDS
// oder aus der Datei FUNDUS_SEED_FILE.
// Die Wörter werden nur einmalig gelesen und sofort nach Verwendung aus dem RAM gelöscht.
func loadSeedWords(cfg *config.Config) []string {
	// Option 1: Datei (sicherer als Env-Variable)
	if cfg.SeedFile != "" {
		data, err := os.ReadFile(cfg.SeedFile)
		if err == nil {
			words := strings.Fields(string(data))
			// Datei-Inhalt im RAM bereinigen
			for i := range data { data[i] = 0 }
			if len(words) >= 10 {
				return words
			}
		}
	}
	// Option 2: Env-Variable (Fallback)
	raw := os.Getenv("FUNDUS_SEED_WORDS")
	if raw != "" {
		return strings.Fields(raw)
	}
	return nil
}

// topologyP2PAdapter verbindet topology.Manager mit p2p.Node.
type topologyP2PAdapter struct{ n p2p.P2PNode }

func (a *topologyP2PAdapter) ID() interface{ String() string } { return a.n.ID() }
func (a *topologyP2PAdapter) Publish(ctx context.Context, topic string, data []byte) error {
	return a.n.Publish(ctx, topic, data)
}
func (a *topologyP2PAdapter) SetTopicHandler(topic string, h func([]byte)) {
	a.n.SetTopicHandler(topic, h)
}
func (a *topologyP2PAdapter) DHTput(ctx context.Context, k string, v []byte) error {
	return a.n.DHTput(ctx, k, v)
}
func (a *topologyP2PAdapter) DHTget(ctx context.Context, k string) ([]byte, error) {
	return a.n.DHTget(ctx, k)
}

// isReplayIncompatibility erkennt Chain-Ladefehler, die auf einem inkompatiblen
// gespeicherten Format beruhen (z.B. State-Root-Versionssprung nach einem
// Update) — im Gegensatz zu transienten Fehlern. Nur bei solchen Fehlern setzt
// der Node die Block-Historie automatisch zurück (Genesis bleibt erhalten).
func isReplayIncompatibility(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	// Typische Marker eines Format-/Versions-Mismatch beim Replay oder schon
	// beim Laden/Prüfen des Genesis (z.B. nach einem State-Root-Versionssprung).
	return strings.Contains(msg, "state_root stimmt nicht") ||
		strings.Contains(msg, "tx_root stimmt nicht") ||
		strings.Contains(msg, "Head-Hash nach Replay") ||
		strings.Contains(msg, "Storage-Reward-Tx im Block") ||
		strings.Contains(msg, "nicht kanonisch") ||
		strings.Contains(msg, "Genesis state_root inkonsistent") ||
		strings.Contains(msg, "persistierter Genesis weicht") ||
		strings.Contains(msg, "Schema-Version inkompatibel")
}

// astwechselMerker: Datei, die einen Neustart wegen eines Astwechsels vermerkt (R983).
var astwechselMerker string

func astwechselVermerken(dataDir, grund string) {
	_ = os.WriteFile(filepath.Join(dataDir, "astwechsel.pending"), []byte(time.Now().Format(time.RFC3339)+" "+grund+"\n"), 0o600)
	api.DiagnoseGeplantesEnde(dataDir, "Astwechsel der Chain: "+grund)
}

// produktionWarten entscheidet, ob der Validator mit dem Bauen noch wartet.
//
//   - Auskunft da, ein Peer ist weiter: warten, bis nachgeladen ist.
//   - Auskunft da, niemand ist weiter: bauen.
//   - Keine Auskunft: Allein im Netz (keine Verbindung) nach 30 s bauen – ein
//     einzelner Node muss arbeiten können. Sind Peers verbunden, die nur noch
//     keine Auskunft geben (sie starten selbst gerade), bis zu 5 Minuten
//     warten. Nach einem Astwechsel bis zu 30 Minuten: Dieser Node hat gerade
//     erfahren, dass sein Stand nicht der gültige war.
func produktionWarten(auskunft bool, peerHoehe, eigeneHoehe uint64, seitStart time.Duration, hatPeers, nachAstwechsel bool) (bool, string) {
	if auskunft {
		if peerHoehe > eigeneHoehe+1 {
			return true, "Peer ist weiter – erst synchronisieren, dann bauen"
		}
		return false, ""
	}
	frist := 30 * time.Second
	grund := "warte auf Auskunft der Peers"
	switch {
	case nachAstwechsel:
		frist, grund = 30*time.Minute, "nach dem Astwechsel: warte auf den Stand der anderen Nodes"
	case hatPeers:
		frist, grund = 5*time.Minute, "Peers verbunden, aber noch ohne Auskunft zur Chain – warte"
	}
	return seitStart < frist, grund
}

// blockBroadcaster ist die minimale Schnittstelle, die der Produktions-Loop zum
// Verteilen neuer Blöcke braucht (erfüllt von p2p.Node).
type blockBroadcaster interface {
	BroadcastBlock(ctx context.Context, blockJSON []byte) error
}

// runBlockProductionLoop ist der automatische PoA-Produktions-Loop. Er tickt im
// BlockTime-Intervall und produziert NUR dann einen Block, wenn dieser Node für
// die nächste Höhe der berechtigte Proposer ist (Round-Robin über das Validator-
// Set). So entsteht auf jeder Höhe genau ein legitimer Block — kein Fork.
//
// Der Loop liest die Adresse für den 'node' (Broadcast) aus dem Closure-Scope.
func runBlockProductionLoop(ctx context.Context, bc *chain.Blockchain, mp *chain.Mempool, bcaster blockBroadcaster, log *zap.Logger) {
	// Feiner Tick (1s), damit die zeitbasierte Fallback-Rotation zügig greift,
	// wenn der primäre Proposer ausfällt. Die tatsächliche Blockrate bleibt durch
	// TurnAt (Rundenfreischaltung) + Mempool geregelt — häufigeres Ticken
	// produziert NICHT mehr Blöcke, es prüft nur öfter, ob dieser Node dran ist.
	// FND-001: Intervall über tickIntervalFor (tick.go) — garantiert positiv.
	ticker := time.NewTicker(tickIntervalFor(chain.BlockTime))
	defer ticker.Stop()
	log.Info("PoA-Produktions-Loop gestartet", zap.Uint64("block_time_s", chain.BlockTime))
	// Erst abgleichen, dann bauen: Ein frisch gestarteter Validator baute sonst
	// sofort eigene Blöcke (Höhe 0, alter Genesis → "ich bin dran") und eröffnete
	// eine eigene Chain, bevor die Verbindung zu den anderen stand.
	loopStart := time.Now()
	peers, _ := bcaster.(interface {
		MaxPeerHeight(time.Duration) (uint64, bool)
	})
	lastWaitLog := time.Time{}
	nachAstwechsel := false
	if astwechselMerker != "" {
		if _, err := os.Stat(astwechselMerker); err == nil {
			nachAstwechsel = true
			log.Info("PoA: Neustart nach einem Astwechsel – baue erst wieder, wenn der Stand der anderen Nodes bekannt und erreicht ist")
		}
	}

	for {
		select {
		case <-ctx.Done():
			log.Info("PoA-Produktions-Loop beendet")
			return
		case <-ticker.C:
			// Nur produzieren, wenn dieser Node für die nächste Höhe dran ist —
			// als primärer Proposer (Runde 0) oder als Fallback, falls der/die
			// primäre(n) Proposer nicht rechtzeitig geliefert haben (Liveness).
			my, round := bc.TurnAt(0)
			if !my {
				continue
			}
			if peers != nil {
				maxH, known := peers.MaxPeerHeight(10 * time.Minute)
				// R983: Wie lange ohne Auskunft der Peers gewartet wird, hängt
				// von der Lage ab (produktionWarten). Vorher waren es immer 30 s –
				// zu kurz, wenn die anderen Nodes selbst gerade starten: Der Node
				// baute dann allein auf seinem alten Stand weiter, verlor den
				// Astvergleich, baute zurück, startete neu – und begann von vorn.
				hatPeers := false
				if pc, ok := bcaster.(interface{ PeerCount() int }); ok {
					hatPeers = pc.PeerCount() > 0
				}
				warten, grund := produktionWarten(known, maxH, bc.Height(), time.Since(loopStart), hatPeers, nachAstwechsel)
				if warten {
					if time.Since(lastWaitLog) > time.Minute {
						lastWaitLog = time.Now()
						log.Info("PoA: "+grund,
							zap.Uint64("eigene_hoehe", bc.Height()), zap.Uint64("peer_hoehe", maxH), zap.Bool("peer_auskunft", known))
					}
					continue
				}
				if nachAstwechsel && known {
					nachAstwechsel = false // wieder im Gleichlauf mit den anderen
					if astwechselMerker != "" {
						_ = os.Remove(astwechselMerker)
					}
					log.Info("PoA: nach dem Astwechsel wieder im Gleichlauf – baue weiter", zap.Uint64("hoehe", bc.Height()))
				}
			}
			// Txs aus dem Mempool nehmen. AUCH OHNE Transaktionen wird ein Block
			// gebaut (alle BlockTime = 5 s): Die Fristen der FND-Sperren zählen
			// in Blöcken – ohne regelmäßige Blöcke dauerten "24 h" bei wenig
			// Betrieb Wochen, und die Reihenfolge der Swap-Fristen kehrte sich um
			// (Käufer hätte SOL zurückholen UND FND einlösen können).
			// Speicher: ~15–25 GB in 10 Jahren für die leeren Blöcke.
			txs := mp.Take(500)
			blk, err := bc.ProduceBlockRound(txs, uint64(time.Now().Unix()), round)
			if err != nil {
				// Produktion fehlgeschlagen (z.B. nicht mein Zug wegen Race, oder
				// alle Txs ungültig). Gültige Txs zurücklegen wäre ideal; hier
				// loggen wir und verwerfen den Versuch (nächster Tick probiert neu).
				log.Warn("PoA: Block-Produktion fehlgeschlagen", zap.Error(err))
				continue
			}
			if len(blk.Transactions) > 0 || blk.Header.Height%720 == 0 {
				// Leere Blöcke nur stündlich loggen (sonst alle 5 s eine Zeile).
				log.Info("PoA: Block produziert",
					zap.Uint64("height", blk.Header.Height),
					zap.Uint64("round", round),
					zap.Int("txs", len(blk.Transactions)))
			}
			// Block an Peers broadcasten, damit sie ihn übernehmen.
			if blockJSON, e := bc.ExportBlockJSON(blk.Header.Height); e == nil {
				if bcaster != nil {
					_ = bcaster.BroadcastBlock(ctx, blockJSON)
				}
			}
		}
	}
}

// runMigrateChain führt die einmalige Migration der JSON-Blöcke in den binären
// Blockstore aus (Aufruf: fundus-node --migrate-chain). Nutzt das konfigurierte
// DataDir, migriert <DataDir>/chain und verifiziert per Head-Hash. Beendet das
// Programm mit Exit-Code 1 bei Fehler.
func runMigrateChain(log *zap.Logger) {
	cfg := config.Load(log)
	chainDir := filepath.Join(cfg.DataDir, "chain")
	fmt.Fprintf(os.Stderr, "Migriere JSON-Blöcke aus %s in den Blockstore …\n", chainDir)

	count, err := chain.MigrateJSONToStore(chainDir, func(h, total uint64) {
		if h%1000 == 0 || h == total {
			fmt.Fprintf(os.Stderr, "\r  Block %d / %d", h, total)
		}
	})
	fmt.Fprintln(os.Stderr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FEHLER: %v\n", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "%d Blöcke migriert. Verifiziere (Replay aus DB, Head-Hash) …\n", count)

	if err := chain.VerifyStoreAgainstMeta(chainDir); err != nil {
		fmt.Fprintf(os.Stderr, "VERIFIKATION FEHLGESCHLAGEN: %v\n", err)
		fmt.Fprintln(os.Stderr, "Die alten JSON-Dateien sind unverändert. Node NICHT starten, bis geklärt.")
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "✓ Verifikation OK — Head-Hash stimmt. Migration verlustfrei.")
	fmt.Fprintln(os.Stderr, "Die alten JSON-Dateien bleiben als Backup unter chain/blocks/ erhalten.")
	fmt.Fprintln(os.Stderr, "Node kann jetzt normal gestartet werden.")
}


// runResetChain sichert das Chain-Verzeichnis (Umbenennen) für einen bewussten
// Neustart ab Genesis beim nächsten Start. Nichts wird gelöscht.
func runResetChain(log *zap.Logger) {
	cfg := config.Load(log)
	chainDir := filepath.Join(cfg.DataDir, "chain")
	if _, err := os.Stat(chainDir); err != nil {
		fmt.Println("Kein Chain-Verzeichnis gefunden:", chainDir)
		return
	}
	backup := chainDir + ".reset-" + time.Now().Format("20060102-150405")
	if err := os.Rename(chainDir, backup); err != nil {
		fmt.Println("FEHLER: Sichern fehlgeschlagen:", err)
		os.Exit(1)
	}
	fmt.Println("Chain gesichert nach:", backup)
	fmt.Println("Beim nächsten Start beginnt die Chain neu ab Genesis. Wiederherstellen: Node stoppen,")
	fmt.Println("neues", chainDir, "entfernen und", backup, "zurückbenennen.")
}
