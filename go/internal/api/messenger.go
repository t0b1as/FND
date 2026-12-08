package api

import (
	"errors"
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"go.uber.org/zap"

	"github.com/fundus/node/internal/identity"
	"github.com/fundus/node/internal/messenger"
	"github.com/fundus/node/internal/p2p"
	"github.com/fundus/node/internal/storage"
)

// wsUpgrader erlaubt WebSocket-Verbindungen vom lokalen Browser.
var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	// Nur lokale Verbindungen erlaubt (API bindet auf 127.0.0.1)
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		host := u.Hostname()
		// Localhost immer erlaubt.
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return true
		}
		// LAN-/Private-Netz-Adressen erlauben (der Browser greift über die
		// LAN-IP des Pi zu, z.B. https://10.10.11.39 → Origin ist diese IP).
		if ip := net.ParseIP(host); ip != nil && (ip.IsPrivate() || ip.IsLoopback()) {
			return true
		}
		// Eigene öffentliche Adresse erlauben (R593): Über die Domain kamen
		// bisher KEINE Nachrichten an – das Senden lief als normale Anfrage
		// weiter, die Live-Zustellung hängt aber an dieser Verbindung, und die
		// wurde hier abgewiesen. Der Vergleich geht gegen den Host, den der
		// Browser aufgerufen hat; damit bleiben fremde Seiten ausgesperrt.
		reqHost := r.Host
		if h := r.Header.Get("X-Forwarded-Host"); h != "" {
			reqHost = strings.TrimSpace(strings.Split(h, ",")[0])
		}
		if hh, _, err := net.SplitHostPort(reqHost); err == nil {
			reqHost = hh
		}
		if reqHost != "" && strings.EqualFold(host, reqHost) {
			return true
		}
		return false
	},
}

// Session hält die Sitzungsdaten eines angemeldeten Nutzers im RAM.
// Wird beim Tab-Schließen / Neustart verworfen.
type Session struct {
	// 2FA
	totp         *identity.TOTPManager // nil wenn TOTP nicht eingerichtet
	totpVerified bool                  // true nach erfolgreichem TOTP-Code
	identity     *identity.Identity
	messenger    *messenger.Messenger
	history      *messenger.HistoryStore // persistenter, verschlüsselter Verlauf
	wsConns      []*websocket.Conn
	wsMu         sync.Mutex

	// Doppelte Zustellung abfangen (R667). Dieselbe Nachricht kommt über
	// mehrere Wege an: direkt, aus dem Postfach, über den Abgleich mit den
	// eigenen Nodes. Die bisherige Prüfung fragte erst den Verlauf und legte
	// die Nachricht DANACH ab – kamen zwei Wege fast gleichzeitig an, bestanden
	// beide die Prüfung und die Nachricht erschien zweimal. Hier wird die
	// Kennung unter EINER Sperre geprüft und vorgemerkt, es passt also nichts
	// mehr dazwischen. Wirkt auch, wenn gar kein Verlauf vorhanden ist.
	gesehen   map[string]time.Time
	gesehenMu sync.Mutex

	// Präsenz: letzte Aktivität (Unix-Sekunden, jede API-Anfrage der Sitzung)
	// und "für andere unsichtbar". Der NODE meldet aktive Sitzungen als online –
	// unabhängig von Browser-Zeitgebern (Hintergrund-Tabs, Handys).
	lastActive     atomic.Int64
	presenceHidden atomic.Bool
}

// broadcastWS sendet eine Nachricht an ALLE aktiven WebSockets dieser Session
// (Messenger-Seite + globale Benachrichtigung + evtl. mehrere Tabs). Tote
// Verbindungen werden entfernt. Gibt true zurück, wenn mind. eine erreicht wurde.
func (s *Session) broadcastWS(payload interface{}) bool {
	s.wsMu.Lock()
	defer s.wsMu.Unlock()
	alive := s.wsConns[:0]
	sent := false
	for _, c := range s.wsConns {
		if c == nil {
			continue
		}
		if err := c.WriteJSON(payload); err == nil {
			alive = append(alive, c)
			sent = true
		} else {
			_ = c.Close()
		}
	}
	s.wsConns = alive
	return sent
}

func (s *Session) addWS(c *websocket.Conn) {
	s.wsMu.Lock()
	// Verbindungslimit: bei Seitenwechseln sammeln sich sonst WS-Verbindungen an
	// (jede mit Ping-Goroutine) → Ressourcen-Leak, Node hängt nach einer Weile.
	// Max. 3 pro Session (Messenger-Tab + globale Benachrichtigung + Reserve);
	// älteste darüber schließen.
	const maxWS = 3
	for len(s.wsConns) >= maxWS {
		old := s.wsConns[0]
		s.wsConns = s.wsConns[1:]
		if old != nil {
			_ = old.Close()
		}
	}
	s.wsConns = append(s.wsConns, c)
	s.wsMu.Unlock()
}

func (s *Session) removeWS(c *websocket.Conn) {
	s.wsMu.Lock()
	out := s.wsConns[:0]
	for _, x := range s.wsConns {
		if x != c {
			out = append(out, x)
		}
	}
	s.wsConns = out
	s.wsMu.Unlock()
}

// sessionStore verwaltet aktive Sitzungen (FundusID → Session).
var (
	sessionMu    sync.RWMutex
	sessionStore = make(map[string]*Session)
	// sessionTokens ordnet ein zufälliges Cookie-Token einer FundusID zu.
	// So bleibt man über einen HttpOnly-Cookie angemeldet, ohne dass die
	// FundusID selbst im Cookie steht (Token ist nicht zurückrechenbar).
	sessionTokens = make(map[string]string) // token → fundusID
)

// newSessionToken erzeugt ein kryptografisch zufälliges Session-Token.
func newSessionToken() string {
	b := make([]byte, 32)
	_, _ = crand.Read(b)
	return hex.EncodeToString(b)
}

// =============================================================================
//  Routen
// =============================================================================

func (s *Server) registerMessengerRoutes() {
	g := s.router.Group("/api/v1")
	{
		// Identitäts-Ableitung (Argon2id auf Server-Seite)
		g.POST("/identity/derive", s.loginThrottleMiddleware(), s.identityDerive) // Anmeldebremse (öffentlich)
		mailboxPumpOnce.Do(func() { go s.mailboxPumpLoop() })                     // Postfächer serverseitig abholen
		g.GET("/identity/me", s.identityMe)
		g.GET("/identity/seed", s.identitySeedWords)             // Wallet-Seed anzeigen (eigene Session)
		g.POST("/identity/email-dir/publish", s.emailDirPublish) // opt-in email→FundusID
		g.GET("/identity/email-dir/lookup", s.emailDirLookup)    // email → FundusID nachschlagen
		g.POST("/identity/keydir/publish", s.keyDirPublish)      // eigenen X25519-PubKey veröffentlichen
		g.GET("/identity/keydir/lookup", s.keyDirLookup)         // FundusID → X25519-PubKey nachschlagen
		g.POST("/identity/logout", s.identityLogout)
		g.POST("/identity/sign", s.identitySign) // signiert eine Nachricht mit dem Session-Schlüssel

		// Messenger
		g.POST("/messenger/send", s.messengerSend)
		g.POST("/messenger/read", s.messengerMarkRead)
		g.POST("/messenger/decrypt", s.messengerDecrypt)
		g.POST("/messenger/presence", s.messengerPresence)
		g.POST("/identity/name", s.identitySetName)      // Anzeigenamen setzen
		g.GET("/identity/names", s.identityNames)        // Anzeigenamen nachschlagen
		g.GET("/identity/avatar/:fid", s.identityAvatar) // Profilbild (geprüft)
		g.GET("/messenger/online", s.messengerOnline)
		g.GET("/messenger/contacts", s.messengerContacts)
		g.POST("/messenger/contacts/sync", s.contactsSync)     // verschlüsselte Liste speichern
		g.GET("/messenger/contacts/load", s.contactsLoad)      // verschlüsselte Liste abrufen
		g.POST("/messenger/mailbox/deposit", s.mailboxDeposit) // Offline-Nachricht ablegen
		g.GET("/messenger/mailbox/fetch", s.mailboxFetch)      // eigene wartende Nachrichten abholen
		g.GET("/messenger/whoami", s.messengerWhoami)
		g.POST("/messenger/contacts", s.messengerAddContact)
		g.GET("/messenger/history", s.messengerHistory)
		// Bearbeiten, Löschen, Verlauf leeren (R662)
		g.POST("/messenger/edit", s.messengerEdit)
		g.POST("/messenger/delete", s.messengerDelete)
		g.POST("/messenger/clear", s.messengerClear)

		// WebSocket für Echtzeit-Nachrichten
		g.GET("/messenger/ws", s.messengerWebSocket)
		g.GET("/messenger/ice", s.messengerICE)
	}
}

// =============================================================================
//  Identity Endpoints
// =============================================================================

// buildSession baut die Laufzeit-Session einer Identität auf (Messenger,
// verschlüsselter Verlauf, Empfangs-Handler). Gemeinsamer Weg für den Login und
// die Wiederherstellung nach einem Neustart des Nodes.
func (s *Server) buildSession(id *identity.Identity) *Session {
	// Hinterlegte Wallet (verschlüsselt, lokal) übernehmen – kein Argon2.
	s.loadWalletLink(id)
	// Session anlegen
	sess := &Session{
		identity: id,
	}

	// Messenger-Instanz mit P2P-Adapter erstellen
	if s.node != nil {
		p2pAdapter := &p2pMessengerAdapter{node: s.node}
		sess.messenger = messenger.New(id, p2pAdapter, s.log)
		// Quittungen zusätzlich ins Postfach (siehe SendReceipt).
		sess.messenger.SetSentHook(func(rid string, m *messenger.Message) {
			s.depositMailbox(context.Background(), rid, m)
		})
		// Resolver für gerichtete Zustellung: FundusID → Peer-ID aus dem keydir.
		sess.messenger.SetPeerIDResolver(func(fundusID string) string {
			if rec, e := s.store.Get(storage.RecordKeyDir, "keydir:"+strings.ToLower(fundusID)); e == nil && rec != nil {
				if pid, ok := rec.Data["peer_id"].(string); ok {
					return pid
				}
			}
			return ""
		})
		// R963: hybrid verschlüsseln, sobald der Empfänger einen ML-KEM-Schlüssel
		// im geprüften Verzeichnis hat.
		sess.messenger.SetKEMResolver(s.keydirKEM)
		// Mehrgeräte-Betrieb (R586): alle Nodes dieses Kontos.
		sess.messenger.SetPeerIDsResolver(func(fundusID string) []string {
			rec, e := s.store.Get(storage.RecordKeyDir, "keydir:"+strings.ToLower(fundusID))
			if e != nil || rec == nil {
				return nil
			}
			return keydirPeers(rec.Data)
		})

		// Persistenten, verschlüsselten Verlauf-Store anlegen (best effort).
		if s.cfg != nil && s.cfg.DataDir != "" {
			if hs, herr := messenger.NewHistoryStore(s.cfg.DataDir, id); herr == nil {
				sess.history = hs
				// TTL: Nachrichten älter als die Aufbewahrungsfrist entfernen
				// (geht nur mit dem Schlüssel, also beim Login des Nutzers).
				if days := s.cfg.TTLHistoryDays; days > 0 {
					go func() {
						if n, _ := hs.Prune(time.Duration(days) * 24 * time.Hour); n > 0 {
							s.log.Info("Verlauf ausgedünnt (TTL)", zap.Int("nachrichten", n))
						}
					}()
				}
			} else {
				s.log.Warn("Verlauf-Store konnte nicht angelegt werden", zap.Error(herr))
			}
		}

		// Eingehende Nachrichten an WebSocket weiterleiten + im Verlauf sichern.
		sess.messenger.OnMessage(func(msg *messenger.Message, payload *messenger.Payload) {
			// R939: Partner-Freigaben sind keine Chatnachrichten – verarbeiten,
			// nicht in den Verlauf.
			if msg.Type == messenger.TypePartner {
				if payload != nil && payload.Partner != nil && sess.nachrichtNeu(msg.ID) {
					s.partnerNachricht(sess, msg.SenderID, payload.Partner, msg.Timestamp)
				}
				return
			}
			// Quittungen (delivered/read) aktualisieren den Status der AUSGEHENDEN
			// Nachricht und werden als kompaktes Status-Update an den WS gereicht.
			if msg.Type == messenger.TypeReceipt && payload != nil && payload.ReceiptFor != "" {
				at := msg.Timestamp
				if sess.history != nil {
					_, _ = sess.history.UpdateReceipt(msg.SenderID, payload.ReceiptFor, payload.ReceiptKind, at)
				}
				sess.broadcastWS(gin.H{
					"type":         "receipt",
					"receipt_for":  payload.ReceiptFor,
					"receipt_kind": payload.ReceiptKind,
					"peer_id":      msg.SenderID,
					"ts":           at,
				})
				return
			}

			// Bearbeiten und Löschen (R662): Ändern den vorhandenen Verlauf,
			// statt einen neuen Eintrag zu erzeugen. VOR der Bekanntheitsprüfung,
			// denn sie tragen eine eigene Kennung und sollen auch dann greifen,
			// wenn die Ursprungsnachricht längst bekannt ist.
			// Das Gegenüber hat den gemeinsamen Verlauf gelöscht und bittet
			// uns, dasselbe zu tun (R663). Wir folgen dem, weil beide Seiten
			// das ausdrücklich so gewählt haben.
			if payload != nil && payload.ClearConv {
				// R818: Welches Gespräch? Vom Gegenüber: das mit ihm. Von uns
				// selbst (Bitte an die eigenen anderen Nodes): das in ClearMit.
				peer := strings.ToLower(msg.SenderID)
				if sess.identity != nil && peer == strings.ToLower(sess.identity.FundusID) {
					peer = payload.ClearMit
				}
				if peer == "" {
					return
				}
				// Nur bis zum Zeitpunkt der Bitte – sie kann verspätet aus dem
				// Postfach kommen und darf neuere Nachrichten nicht wegnehmen.
				if sess.history != nil {
					_ = sess.history.ClearConvBis(peer, msg.Timestamp)
				}
				sess.broadcastWS(gin.H{
					"type":    "msgchange",
					"peer_id": peer,
					"clear":   true,
					"ts":      msg.Timestamp,
				})
				return
			}
			if payload != nil && (payload.EditFor != "" || payload.DeleteFor != "") {
				peer := msg.SenderID
				if sess.history != nil {
					if payload.EditFor != "" {
						_, _ = sess.history.UpdateText(peer, payload.EditFor,
							payload.Text, msg.Timestamp)
					} else {
						// Nur eigene Nachrichten darf das Gegenüber bei uns
						// entfernen – sonst könnte jemand unsere eigenen
						// Beiträge aus unserem Verlauf löschen lassen.
						if eigen, err := s.istEigeneNachricht(sess, peer, payload.DeleteFor); err == nil && !eigen {
							_, _ = sess.history.DeleteEntry(peer, payload.DeleteFor)
						}
					}
				}
				sess.broadcastWS(gin.H{
					"type":       "msgchange",
					"peer_id":    peer,
					"edit_for":   payload.EditFor,
					"delete_for": payload.DeleteFor,
					"text":       payload.Text,
					"ts":         msg.Timestamp,
				})
				return
			}

			// Bereits bekannt? Dieselbe Nachricht kommt über mehrere Wege an
			// (direkt, Postfach, nach Neustart erneut). Dann weder anzeigen
			// noch benachrichtigen – sonst erscheint sie mehrfach (R582/R667).
			if payload != nil && payload.Signal == nil {
				if !sess.nachrichtNeu(msg.ID) {
					return
				}
				if sess.history != nil && msg.ID != "" && sess.history.Known(msg.ID) {
					return
				}
			}

			// Verlauf persistieren (eingehend). payload ist bereits entschlüsselt.
			// Anruf-Signale (SDP/ICE) sind keine Nachrichten → nicht in den Verlauf.
			if sess.history != nil && payload != nil && payload.Signal == nil {
				he := messenger.HistoryEntry{
					ID:        msg.ID,
					PeerID:    msg.SenderID,
					Outgoing:  false,
					Type:      string(msg.Type),
					Text:      payload.Text,
					FileHash:  payload.FileHash,
					FileName:  payload.FileName,
					FileSize:  payload.FileSize,
					Mime:      payload.MimeType,
					Timestamp: msg.Timestamp,
				}
				_ = sess.history.Append(he)
				s.shareHistoryEntry(sess, he)    // an die eigenen Nodes verteilen (R584)
				s.forwardHistoryToHome(sess, he) // Gast-Node: auch beim Heim-Node ablegen
			}
			sess.wsMu.Lock()
			nConns := len(sess.wsConns)
			sess.wsMu.Unlock()
			if nConns > 0 {
				// msg + entschlüsselte payload zusammen senden, damit das Frontend
				// den Text direkt hat (kein zweiter decrypt-Roundtrip, der bei
				// Cookie-/Session-Problemen scheitern und leere Nachrichten erzeugen kann).
				out := gin.H{
					"id": msg.ID, "sender_id": msg.SenderID, "recipient_id": msg.RecipientID,
					"type": msg.Type, "ts": msg.Timestamp, "sender_pub_x": msg.SenderPubX,
				}
				if payload != nil {
					out["text"] = payload.Text
					out["sender_name"] = payload.SenderName
					out["file_hash"] = payload.FileHash
					out["file_name"] = payload.FileName
					out["file_size"] = payload.FileSize
					out["mime_type"] = payload.MimeType
					if payload.Signal != nil {
						out["signal"] = payload.Signal // WebRTC-Signal (Anruf)
					}
					out["decrypted"] = true
				}
				// R690: Anrufsignale an jeder Stufe sichtbar machen. Ich habe vier
				// Versuche lang geraten, wo es hängt – ohne Spur ist das nicht zu
				// entscheiden. Die Zeile sagt: Signal da, wie viele Verbindungen
				// erreicht, und ob eine Push-Anmeldung vorliegt.
				if payload != nil && payload.Signal != nil && s.log != nil {
					s.log.Info("Anrufsignal empfangen",
						zap.String("art", string(payload.Signal.Type)),
						zap.String("von", msg.SenderID),
						zap.Int("ws_verbindungen", sess.wsAnzahl()),
						zap.Bool("push_anmeldung", s.hatPushAnmeldung(sess.identity.FundusID)))
				}
				if !sess.broadcastWS(out) {
					s.log.Warn("WS-Zustellung fehlgeschlagen")
				}
			} else {
				s.log.Warn("Nachricht empfangen, aber kein aktiver WebSocket (Frontend nicht verbunden)")
			}
			// Push IMMER verschicken (R596): Bisher nur, wenn gar keine
			// Verbindung offen war. Ein zuhause geöffneter Browser galt als
			// Zustellung – das Handy bekam dann nie eine Benachrichtigung.
			// Ob die Meldung angezeigt wird, entscheidet jetzt das Gerät
			// selbst: Wer den Messenger gerade offen und im Blick hat,
			// unterdrückt sie (siehe sw.js).
			s.notifyIncomingMsg(sess, payload)
		})
	}
	s.loadOwnName(sess) // gespeicherten Anzeigenamen übernehmen
	return sess
}

// identityDerive leitet eine Identität aus Email + Passwort ab.
// Die Ableitung passiert server-seitig (Argon2id ~3-6s).
// Der Private Key bleibt im RAM der Session.
//
// POST /api/v1/identity/derive
// Body: { "email": "...", "password": "..." }
func (s *Server) identityDerive(c *gin.Context) {
	var req struct {
		Email    string   `json:"email"`
		Password string   `json:"password"`
		Words    []string `json:"words"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	s.log.Info("Identitätsableitung startet…")
	var id *identity.Identity
	var err error
	if len(req.Words) > 0 {
		// Login direkt mit den Seed-Wörtern (ergibt dieselbe Identität wie email+pw).
		id, err = identity.DeriveFromWords(req.Words)
	} else if req.Email != "" && req.Password != "" {
		id, err = identity.Derive(req.Email, req.Password)
	} else {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email+passwort ODER seed-wörter erforderlich"})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Passwort und Email sofort aus Request-Struct löschen
	req.Password = ""
	req.Email = ""

	// Session anlegen (Messenger, Verlauf, Empfangs-Handler)
	sess := s.buildSession(id)

	sessionMu.Lock()
	// Altes Cookie-Token invalidieren, falls vorhanden (sonst sammeln sich
	// mehrere gültige Sessions an → Badge und Messenger können unterschiedliche
	// Identitäten sehen). Ein Browser = eine aktive Session.
	forgetOld := ""
	if oldToken, err := c.Cookie("fundus_session"); err == nil && oldToken != "" {
		forgetOld = oldToken
		if oldFid, ok := sessionTokens[oldToken]; ok {
			delete(sessionTokens, oldToken)
			if oldFid != id.FundusID {
				delete(sessionStore, oldFid) // andere Wallet war eingeloggt → entfernen
			}
		}
	}
	sessionStore[id.FundusID] = sess
	// Sicheres Session-Token erzeugen und als HttpOnly-Cookie setzen, damit die
	// Anmeldung Reloads und Browser-Neustarts übersteht.
	token := newSessionToken()
	sessionTokens[token] = id.FundusID
	sessionMu.Unlock()
	// Über Neustarts/Updates hinweg: verschlüsselt ablegen (Schlüssel = Token).
	s.forgetSession(forgetOld)
	s.persistSession(token, id)
	s.kontoAnmeldungVermerken(id.FundusID, id.ChainAddr()) // R930: Kontenübersicht
	go s.partnerNachAnmeldung(sess)                         // R939: Partner-Anzeigen versiegelt erneuern

	// Cookie: HttpOnly, SameSite=Lax OHNE Secure. Mit selbstsigniertem Zertifikat
	// speichert/sendet Chrome Secure-Cookies unzuverlässig; Lax reicht, weil alle
	// Requests same-origin sind (Frontend und API auf demselben Host).
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie("fundus_session", token, 30*24*3600, "/", "", false, true)
	s.log.Info("Identität abgeleitet", zap.String("fundusID", id.FundusID[:10]+"…"))

	// Eigenen X25519-PubKey ins Verzeichnis stellen, damit andere an diese
	// Adresse verschlüsselt senden können (Keyserver-Prinzip). ensureKeyDir
	// hält dabei den Heim-Node fest (home_peer) und überschreibt ihn nie.
	s.ensureKeyDir(c, id)

	c.JSON(http.StatusOK, gin.H{
		"fundus_id":  id.FundusID,
		"public_key": id.PublicKeyHex,
		"derived_at": id.DerivedAt,
		"note":       "Sitzung übersteht Neustarts (verschlüsselt, Schlüssel nur im Browser-Cookie)",
		"kdf":        "Argon2id v2 (512 MiB, t=4, ~11s Pi 3)",
	})
}

func (s *Server) identityMe(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}
	rec := sess.identity.PublicRecord()
	// Sicherstellen, dass der PubKey im Verzeichnis steht (auch bei Cookie-Login,
	// der identityDerive nicht durchläuft) — sonst kann niemand an diese Adresse
	// verschlüsselt senden.
	s.ensureKeyDir(c, sess.identity)
	// wallet_address ist die ECHTE Chain-Adresse (secp256k1), von der FND
	// gesendet/empfangen wird — abgeleitet aus demselben Login. Die FundusID
	// (Ed25519) ist die Messenger-/Kontakt-Identität.
	// KEIN Rückfall auf die Fundus-ID: sie hat dasselbe Format wie eine
	// Wallet-Adresse, FND dorthin wären verloren. Leer = Wallet noch nicht
	// geöffnet/hinterlegt (Wallet-Seite: "Wallet öffnen").
	walletAddr := sess.identity.ChainAddr()
	c.JSON(http.StatusOK, gin.H{
		"fundus_id":       rec.FundusID,
		"wallet_address":  walletAddr,
		"wallet_linked":   s.linkedAddress(sess.identity) != "",
		"display_name":    s.ownDisplayName(sess),
		"avatar_hash":     s.ownAvatarHash(sess),
		"ed25519_pub_key": rec.Ed25519PubKey,
		"created_at":      rec.CreatedAt,
	})
}

// identitySign signiert eine Nachricht (z.B. einen Vertrags-Hash) mit dem
// Ed25519-Schlüssel der angemeldeten Identität. Setzt eine aktive Session voraus
// (der Nutzer muss vorher /identity/derive mit seinen Zugangsdaten aufrufen —
// erst dann liegt der private Schlüssel vor). Ohne Session: 401.
// identityLogout meldet ab: löscht das Session-Cookie und die Token-Zuordnung.
// POST /api/v1/identity/logout
func (s *Server) identityLogout(c *gin.Context) {
	if token, err := c.Cookie("fundus_session"); err == nil && token != "" {
		sessionMu.Lock()
		if fid, ok := sessionTokens[token]; ok {
			delete(sessionStore, fid) // Session komplett entfernen
		}
		delete(sessionTokens, token)
		sessionMu.Unlock()
		s.forgetSession(token)
	}
	// Cookie im Browser löschen (maxAge negativ).
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie("fundus_session", "", -1, "/", "", false, true)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) identitySign(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet — bitte zuerst mit Zugangsdaten anmelden"})
		return
	}
	var req struct {
		Message string `json:"message" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	sig, err := sess.identity.Sign([]byte(req.Message))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Signatur fehlgeschlagen: " + err.Error()})
		return
	}
	rec := sess.identity.PublicRecord()
	c.JSON(http.StatusOK, gin.H{
		"signature":       sig,
		"fundus_id":       rec.FundusID,
		"wallet_address":  rec.FundusID,
		"ed25519_pub_key": rec.Ed25519PubKey,
	})
}

// =============================================================================
//  Messenger Endpoints
// =============================================================================

// messengerSend verschlüsselt und sendet eine Nachricht.
//
// POST /api/v1/messenger/send
// Body: { "recipient_id": "0x...", "recipient_pub_key": "04...", "text": "...", "type": "text" }
func (s *Server) messengerSend(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.messenger == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}

	var req struct {
		RecipientID     string                `json:"recipient_id"`
		RecipientPubKey string                `json:"recipient_pub_key"`
		Text            string                `json:"text,omitempty"`
		FileHash        string                `json:"file_hash,omitempty"`
		FileName        string                `json:"file_name,omitempty"`
		FileSize        int64                 `json:"file_size,omitempty"`
		MimeType        string                `json:"mime_type,omitempty"`
		Signal          *messenger.SignalMsg  `json:"signal,omitempty"`
		Type            messenger.MessageType `json:"type"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Empfänger-PubKey fehlt? Im Schlüssel-Verzeichnis nachschlagen (damit man an
	// beliebige Adressen senden kann, ohne den Key vorher zu kennen).
	if req.RecipientPubKey == "" && req.RecipientID != "" {
		rid := strings.ToLower(req.RecipientID)
		// Lokalen Cache ZUERST (niedrige Latenz — kein Netzwerk-Roundtrip pro
		// Nachricht). Peer-Request nur, wenn lokal nichts da ist.
		rec, _ := s.store.Get(storage.RecordKeyDir, "keydir:"+rid)
		if rec == nil && s.node != nil {
			if dr := s.keydirAusNetz(s.node.RequestKeyDir(c.Request.Context(), rid), rid); dr != nil { // R955: geprüft
				rec = dr
			}
		}
		if rec == nil && s.node != nil {
			if raw, derr := s.node.DHTget(c.Request.Context(), "/fundus/keydir/"+rid); derr == nil {
				if dr := s.keydirAusNetz(raw, rid); dr != nil {
					rec = dr
				}
			}
		}
		if rec != nil {
			if x, ok := rec.Data["x25519"].(string); ok && x != "" {
				req.RecipientPubKey = x
				if fdid, ok2 := rec.Data["fundus_id"].(string); ok2 && fdid != "" {
					req.RecipientID = strings.ToLower(fdid)
				}
			}
		}
		// R687: Fehlt der Eintrag HIER, heißt das nicht, dass es ihn nicht gibt
		// – nur dass dieser Node ihn nicht hat. Also bei den Nachbarn nachfragen,
		// bevor aufgegeben wird. Das war die Ursache dafür, dass Anrufe nur in
		// eine Richtung funktionierten.
		if req.RecipientPubKey == "" {
			if x := s.keyDirHolen(c.Request.Context(), req.RecipientID); x != "" {
				req.RecipientPubKey = x
			}
		}
		if req.RecipientPubKey == "" {
			// Kein PubKey verfügbar (Empfänger war nie online). Statt abzubrechen:
			// Nachricht in die lokale Ausgangs-Warteschlange legen. Ein Worker
			// stellt sie zu, sobald der Empfänger online geht und seinen PubKey
			// veröffentlicht. So gehen Nachrichten an noch-nie-online Empfänger
			// nicht verloren (dezentrales Store-and-Forward).
			var rnd [8]byte
			_, _ = crand.Read(rnd[:])
			senderFid := ""
			if sess := s.getSession(c); sess != nil && sess.identity != nil {
				senderFid = strings.ToLower(sess.identity.FundusID)
			}
			obID := "outbox:" + senderFid + ":" + strconv.FormatInt(time.Now().UnixNano(), 36) + hex.EncodeToString(rnd[:])
			obRec := &storage.Record{
				ID:   obID,
				Type: storage.RecordOutbox,
				Data: map[string]any{
					"sender": senderFid, "recipient": rid,
					"text": req.Text, "msg_type": string(req.Type),
					"file_hash": req.FileHash, "file_name": req.FileName,
					"queued_at": time.Now().Unix(),
				},
			}
			_ = s.store.Put(obRec)
			// R684: Anruf-Signale NICHT einreihen. Ein Anruf, der in einer
			// Warteschlange liegt, ist wertlos – er müsste jetzt klingeln.
			// Schlimmer noch: Der Anrufer bekam "ok" zurück, hörte seinen
			// eigenen Wählton und wartete auf jemanden, der nie etwas
			// mitbekommt. Lieber ein klarer Fehler.
			if req.Type == messenger.TypeSignal {
				s.log.Warn("Anruf nicht zustellbar – Schlüssel des Empfängers unbekannt",
					zap.String("to", rid[:10]+"…"))
				c.JSON(http.StatusServiceUnavailable, gin.H{
					"error": "Der Empfänger war noch nie online – ein Anruf ist erst " +
						"möglich, wenn er sich einmal angemeldet hat."})
				return
			}
			s.log.Info("Nachricht in Ausgangs-Warteschlange (Empfänger noch ohne PubKey)", zap.String("to", rid[:10]+"…"))
			c.JSON(http.StatusOK, gin.H{"ok": true, "queued": true, "note": "Empfänger noch nie online — Nachricht wird zugestellt sobald erreichbar"})
			return
		}
	}

	var (
		msg *messenger.Message
		err error
	)

	// R794: Fehlt der Typ, aber Text ist da, ist es eindeutig eine
	// Textnachricht. Bisher kam dann "unbekannter Typ" zurück – und zwei
	// automatische Nachrichten (Verkauf, Fahrt) sowie die Versandadresse beim
	// Kauf scheiterten daran, die letzte vermutlich schon seit Langem, weil der
	// Fehler im Browser still verschluckt wurde.
	if req.Type == "" && req.Text != "" && req.FileHash == "" && req.Signal == nil {
		req.Type = messenger.TypeText
	}
	switch req.Type {
	case messenger.TypeText:
		msg, err = sess.messenger.Send(c.Request.Context(),
			req.RecipientID, req.RecipientPubKey, req.Text)

	case messenger.TypeFile:
		msg, err = sess.messenger.SendFile(c.Request.Context(),
			req.RecipientID, req.RecipientPubKey,
			req.FileHash, req.FileName, req.MimeType, req.FileSize)

	case messenger.TypeSignal:
		if req.Signal == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "signal fehlt"})
			return
		}
		// R685: Empfänger auf DIESEM Node? Dann direkt zustellen.
		//
		// Die Zustellung läuft sonst ausschließlich über P2P an die Peer-
		// Kennungen des Empfängers. Sind beide beim selben Node angemeldet, ist
		// das die EIGENE Kennung – und an sich selbst kann ein Node nicht
		// zustellen. Deshalb klingelte es von Node zu Node, aber nicht zwischen
		// zwei Konten auf demselben Gerät.
		//
		// Verschlüsseln ist hier unnötig: Die Nutzlast verlässt den Node nicht,
		// und beide Sitzungen liegen ohnehin in seinem Speicher.
		// R688: Lokale Zustellung ZUSÄTZLICH, nicht ANSTATT.
		//
		// In R685 stand hier ein return. Ist das Zielkonto auch auf DIESEM Node
		// angemeldet, wurde dadurch nur diese eine Sitzung bedient und die
		// Zustellung an die übrigen Geräte fiel aus. Vom 71er aus klingelte es
		// deshalb nirgends sonst – obwohl der Anruf als erfolgreich galt.
		//
		// Ein Konto kann auf mehreren Nodes angemeldet sein, und bei einem Anruf
		// sollen ALLE Geräte klingeln. Also: lokal zustellen UND über das Netz
		// an die übrigen Geräte schicken.
		// R689: Meldung an ALLE Nodes des Empfängers, unabhängig vom Signalweg.
		// Push-Anmeldungen liegen nur dort, wo sie erteilt wurden – ohne diesen
		// Weg klingelt es nur, wenn der Messenger gerade offen ist.
		switch req.Signal.Type {
		case messenger.SignalCallAudio, messenger.SignalCallVideo:
			name := "jemandem"
			if sess.identity != nil {
				name = s.displayNameFor(sess.identity.FundusID)
			}
			s.anrufMeldungVerteilen(req.RecipientID, name,
				req.Signal.Type == messenger.SignalCallVideo)
		}

		lokal := s.signalLokalZustellen(sess, req.RecipientID, *req.Signal)
		msg, err = sess.messenger.SendSignal(c.Request.Context(),
			req.RecipientID, req.RecipientPubKey, *req.Signal)
		if err != nil && lokal {
			// Weiterreichen misslungen, aber hier klingelt es. Das ist kein
			// Fehler für den Anrufer – nur die anderen Geräte bleiben still.
			s.log.Warn("Anruf nur lokal zugestellt", zap.Error(err))
			c.JSON(http.StatusOK, gin.H{"ok": true, "lokal": true, "netz": false})
			return
		}

	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unbekannter Typ"})
		return
	}

	if err != nil {
		s.internalError(c, err)
		return
	}

	// Ausgehende Nachricht im Verlauf sichern (Klartext liegt in req vor —
	// die gesendete Version ist für den Empfänger verschlüsselt, daher hier
	// separat ablegen, damit der eigene Verlauf lesbar bleibt).
	// Signale (Anruf, ICE, "schreibt …") sind Echtzeit: weder Verlauf noch
	// Postfach – ohne direkte Verbindung nützen sie nichts und würden das Netz
	// nur mit Einträgen fluten.
	isSignal := req.Type == messenger.TypeSignal
	if sess.history != nil && msg != nil && !isSignal {
		he := messenger.HistoryEntry{
			ID:        msg.ID,
			PeerID:    req.RecipientID,
			Outgoing:  true,
			Type:      string(req.Type),
			Text:      req.Text,
			FileHash:  req.FileHash,
			FileName:  req.FileName,
			FileSize:  req.FileSize,
			Mime:      req.MimeType,
			Timestamp: msg.Timestamp,
		}
		_ = sess.history.Append(he)
		s.shareHistoryEntry(sess, he)    // eigene gesendete Nachricht an die eigenen Nodes (R584)
		s.forwardHistoryToHome(sess, he) // Gast-Node: auch beim Heim-Node ablegen
	}

	// Zusätzlich in die Offline-Mailbox des Empfängers legen (verschlüsselt),
	// damit die Nachricht auch ankommt, wenn der Empfänger gerade nicht online
	// ist — er holt sie beim nächsten Login (hier oder auf einem anderen Node) ab.
	// Nachvollziehbar protokollieren (R614): Bei Zustellproblemen war bisher
	// nicht erkennbar, ob der Versuch den Node überhaupt erreicht hat.
	if s.log != nil {
		rid := strings.ToLower(req.RecipientID)
		kurz := rid
		if len(kurz) > 12 {
			kurz = kurz[:12] + "…"
		}
		s.log.Info("Sendeversuch", zap.String("an", kurz),
			zap.String("typ", string(req.Type)), zap.Bool("extern", !isLANRequest(c)))
	}

	// Im Hintergrund (R590): Ablegen und Verteilen hielten die Antwort an den
	// Browser auf – die eigene Nachricht erschien dadurch verzögert im Fenster.
	if msg != nil && !isSignal {
		if env, e := json.Marshal(msg); e == nil {
			rid := strings.ToLower(req.RecipientID)
			var rnd [8]byte
			_, _ = crand.Read(rnd[:])
			mbID := "mailbox:" + rid + ":" + strconv.FormatInt(time.Now().UnixNano(), 36) + hex.EncodeToString(rnd[:])
			mbRec := &storage.Record{
				ID:   mbID,
				Type: storage.RecordMailbox,
				Data: map[string]any{"recipient": rid, "envelope": string(env), "ts": time.Now().Unix()},
			}
			// R810: Empfänger auf DIESEM Node? Dann sofort einspeisen.
			//
			// Auf anderen Nodes wird eine Nachricht beim Eintreffen des
			// Postfach-Eintrags sofort zugestellt – mit Live-Anzeige und
			// Push. Auf demselben Node löst das lokale Ablegen das aber nicht
			// aus: Die Nachricht wartete auf den Abholdurchlauf alle 30
			// Sekunden. Gemeldet als "Push geht nicht, wenn Sender und
			// Empfänger auf demselben Node angemeldet sind".
			//
			// Für Anrufe gibt es diesen Weg seit R685. Eingespeist wird
			// dasselbe Paket wie beim Abholen; der Abholdurchlauf erkennt den
			// Eintrag danach als erledigt, und der Messenger verwirft eine
			// Nachricht ohnehin, deren Kennung er schon kennt.
			if sess.identity != nil && rid != strings.ToLower(sess.identity.FundusID) {
				sessionMu.RLock()
				empf := sessionStore[rid]
				sessionMu.RUnlock()
				if empf != nil && empf.messenger != nil && !drainedMailboxSeen(mbID) {
					envKopie := append([]byte(nil), env...)
					go func() {
						defer func() { _ = recover() }()
						empf.messenger.InjectIncoming(envKopie)
					}()
				}
			}
			go func() {
				defer func() { _ = recover() }()
				_ = s.store.Put(mbRec)
				if s.node != nil {
					if raw, me := json.Marshal(mbRec); me == nil {
						ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
						_ = s.node.Publish(ctx, "fundus.mailbox", raw)
						cancel()
					}
				}
			}()
		}
	}

	c.JSON(http.StatusOK, gin.H{"ok": true, "message_id": msg.ID})
}

// Nachrichten an deren Absender. Das Frontend ruft dies beim Öffnen eines Chats
// für alle noch nicht als gelesen quittierten eingehenden Nachrichten auf.
//
// POST /api/v1/messenger/read
// Body: { "peer_id": "0x...", "peer_pub_key": "...", "message_ids": ["...","..."] }
func (s *Server) messengerMarkRead(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.messenger == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}
	var req struct {
		PeerID     string   `json:"peer_id"`
		PeerPubKey string   `json:"peer_pub_key"`
		MessageIDs []string `json:"message_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.PeerID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "peer_id erforderlich"})
		return
	}
	// PubKey fehlt? Aus dem keydir auflösen (lokal oder per Peer-Request) — genau
	// wie beim Senden. Sonst könnte keine Lesebestätigung verschickt werden.
	if req.PeerPubKey == "" {
		rid := strings.ToLower(req.PeerID)
		var rec *storage.Record
		if s.node != nil {
			if raw := s.node.RequestKeyDir(c.Request.Context(), rid); len(raw) > 0 {
				var dr storage.Record
				if json.Unmarshal(raw, &dr) == nil {
					rec = &dr
				}
			}
		}
		if rec == nil {
			rec, _ = s.store.Get(storage.RecordKeyDir, "keydir:"+rid)
		}
		if rec != nil {
			if x, ok := rec.Data["x25519"].(string); ok && x != "" {
				req.PeerPubKey = x
				if fdid, ok2 := rec.Data["fundus_id"].(string); ok2 && fdid != "" {
					req.PeerID = strings.ToLower(fdid)
				}
			}
		}
	}
	if req.PeerPubKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Empfänger-Schlüssel für Quittung nicht gefunden"})
		return
	}
	sent := 0
	for _, mid := range req.MessageIDs {
		if mid == "" {
			continue
		}
		if err := sess.messenger.SendReceipt(c.Request.Context(),
			req.PeerID, req.PeerPubKey, mid, messenger.ReceiptRead); err == nil {
			sent++
		}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "sent": sent})
}

// messengerHistory liefert den paginierten, entschlüsselten Verlauf einer
// Konversation. 32 Nachrichten pro Seite; mit ?before=<RFC3339> werden die 32
// Nachrichten VOR diesem Zeitstempel geladen (dynamisches Nachladen beim
// Hochscrollen).
// GET /api/v1/messenger/history?peer=<id>&before=<ts>&limit=32
// nachrichtNeu merkt die Kennung vor und sagt, ob sie NEU war (R667).
// Ohne Kennung lässt sich nichts aussagen – dann gilt sie als neu, sonst
// verschwänden Nachrichten ohne ID ganz.
func (sess *Session) nachrichtNeu(id string) bool {
	if id == "" {
		return true
	}
	sess.gesehenMu.Lock()
	defer sess.gesehenMu.Unlock()
	if sess.gesehen == nil {
		sess.gesehen = make(map[string]time.Time, 256)
	}
	if _, da := sess.gesehen[id]; da {
		return false
	}
	// Alte Einträge ausdünnen, damit die Liste nicht unbegrenzt wächst.
	if len(sess.gesehen) > 4000 {
		grenze := time.Now().Add(-6 * time.Hour)
		for k, t := range sess.gesehen {
			if t.Before(grenze) {
				delete(sess.gesehen, k)
			}
		}
	}
	sess.gesehen[id] = time.Now()
	return true
}

// wsAnzahl: wie viele Browser-Verbindungen diese Sitzung gerade hat (R690).
func (sess *Session) wsAnzahl() int {
	if sess == nil {
		return 0
	}
	sess.wsMu.Lock()
	defer sess.wsMu.Unlock()
	return len(sess.wsConns)
}

// signalLokalZustellen reicht ein Anruf-Signal an eine Sitzung weiter, die auf
// DIESEM Node angemeldet ist (R685). Gibt true zurück, wenn zugestellt wurde.
func (s *Server) signalLokalZustellen(sess *Session, empfaenger string, signal messenger.SignalMsg) bool {
	if sess == nil || sess.identity == nil {
		return false
	}
	ziel := strings.ToLower(strings.TrimSpace(empfaenger))
	if ziel == "" || ziel == strings.ToLower(sess.identity.FundusID) {
		return false // an sich selbst wird nicht zugestellt
	}
	sessionMu.RLock()
	empf := sessionStore[ziel]
	sessionMu.RUnlock()
	if empf == nil {
		return false
	}
	// R686: Auch auf dem lokalen Weg benachrichtigen. Das fehlte – und genau
	// deshalb blieb das Handy bei einem Anruf vom selben Node still: kein Ton,
	// keine Vibration. Beides macht das Betriebssystem anhand der Meldung, nicht
	// die Seite. Ohne Meldung passiert nichts, wenn der Bildschirm aus ist.
	name := s.displayNameFor(sess.identity.FundusID)
	switch signal.Type {
	case messenger.SignalCallAudio, messenger.SignalCallVideo, messenger.SignalOffer:
		s.notifyUser(ziel, "messages", "📞 Anruf", "Anruf von "+name, "/messenger", "call", true)
	}

	empf.broadcastWS(gin.H{
		"id":        generateID(),
		"sender_id": strings.ToLower(sess.identity.FundusID),
		"type":      messenger.TypeSignal,
		"ts":        time.Now(),
		"decrypted": true,
		"signal":    signal,
	})
	return true
}

func (s *Server) messengerHistory(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}
	if sess.history == nil {
		c.JSON(http.StatusOK, gin.H{"messages": []any{}, "has_more": false})
		return
	}
	peer := c.Query("peer")
	if peer == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "peer fehlt"})
		return
	}
	limit := 32
	if l := c.Query("limit"); l != "" {
		if v, err := strconv.Atoi(l); err == nil && v > 0 && v <= 100 {
			limit = v
		}
	}
	var before *time.Time
	if b := c.Query("before"); b != "" {
		if t, err := time.Parse(time.RFC3339Nano, b); err == nil {
			before = &t
		}
	}

	// Gast-Node: Verlauf vom Heim-Node einmischen (gedrosselt, Lese-Cache).
	if before == nil && s.homePeerOfSession(sess) != "" {
		s.pullHistoryFromHome(sess, peer)
	}
	entries, hasMore, err := sess.history.Page(peer, before, limit)
	if err != nil {
		s.internalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"messages": entries,
		"has_more": hasMore,
	})
}

// messengerDecrypt entschlüsselt eine eingehende Nachricht.
// Wird vom Browser aufgerufen wenn eine Nachricht per WebSocket eingeht.
//
// POST /api/v1/messenger/decrypt
// Body: Message (JSON)
func (s *Server) messengerDecrypt(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}

	// Vereinfacht: Nachricht kommt als JSON, wir leiten sie intern weiter
	// Die eigentliche Entschlüsselung passiert im Messenger.handleIncoming
	c.JSON(http.StatusOK, gin.H{"note": "Entschlüsselung erfolgt intern im Messenger"})
}

// messengerPresence veröffentlicht den Online-Status.
func (s *Server) messengerPresence(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.messenger == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}
	var req struct {
		Online bool `json:"online"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	sess.presenceHidden.Store(!req.Online) // "für andere sichtbar" dieser Sitzung
	_ = sess.messenger.PublishPresence(c.Request.Context(), req.Online)
	// Auch lokal eintragen: andere Nutzer DIESES Nodes sehen es sofort.
	recordPresence(strings.ToLower(sess.identity.FundusID), req.Online, time.Now().UTC())
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) messengerContacts(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.messenger == nil {
		c.JSON(http.StatusOK, gin.H{"contacts": []string{}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"contacts": sess.messenger.Contacts()})
}

// messengerWhoami gibt die fundus_id + den Ed25519-PublicKey der aktiven
// Messenger-Identität zurück (ohne Seed). Die Marktplatz-Erstellseiten nutzen
// das, um den eigenen Kontakt-Schlüssel ins Inserat einzubetten, damit Käufer
// den Verkäufer direkt verschlüsselt anschreiben können. Leer, wenn keine
// Messenger-Identität aktiv ist (dann erscheint kein Kontakt-Button am Inserat).
func (s *Server) messengerWhoami(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.identity == nil {
		c.JSON(http.StatusOK, gin.H{"active": false})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"active":     true,
		"fundus_id":  sess.identity.FundusID,
		"public_key": sess.identity.PublicKeyHex,
	})
}

func (s *Server) messengerAddContact(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.messenger == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}
	var req struct {
		FundusID      string `json:"fundus_id"`
		Ed25519PubKey string `json:"ed25519_pub_key"`
		X25519PubKey  string `json:"x25519_pub_key"`
		Alias         string `json:"alias"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	sess.messenger.AddContact(&messenger.Contact{
		FundusID:      req.FundusID,
		Ed25519PubKey: req.Ed25519PubKey,
		X25519PubKey:  req.X25519PubKey,
		Alias:         req.Alias,
	})
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// =============================================================================
//  WebSocket für Echtzeit-Nachrichten
// =============================================================================

// messengerWebSocket stellt eine WebSocket-Verbindung für eingehende Nachrichten her.
//
// GET /api/v1/messenger/ws?id=<fundus-id>
func (s *Server) messengerWebSocket(c *gin.Context) {
	// SICHERHEIT: Die Session kommt aus dem Cookie (der WebSocket-Handshake
	// sendet es mit). ?id dient nur noch als Plausibilitätsprüfung – früher
	// konnte jeder mit einer (öffentlichen) FundusID fremde, bereits
	// entschlüsselte Nachrichten mitlesen.
	cs := s.getSession(c)
	if cs == nil || cs.identity == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "nicht angemeldet", "relogin": true})
		return
	}
	fundusID := strings.ToLower(cs.identity.FundusID)
	if q := strings.ToLower(strings.TrimSpace(c.Query("id"))); q != "" && q != fundusID {
		c.JSON(http.StatusForbidden, gin.H{"error": "id passt nicht zur Session"})
		return
	}

	sessionMu.RLock()
	sess, ok := sessionStore[fundusID]
	sessionMu.RUnlock()
	if ok {
	}

	// Nicht über die id gefunden? Über das Session-Cookie versuchen (robuster,
	// falls die id-Schreibweise abweicht oder das Frontend eine andere Adresse
	// mitgibt als die eingeloggte).
	if !ok {
		if cookieSess := s.getSession(c); cookieSess != nil {
			sess = cookieSess
			ok = true
			s.log.Info("WS-Session über Cookie aufgelöst (id-Mismatch)", zap.String("query_id", fundusID[:10]+"…"))
		}
	}

	if !ok {
		s.log.Warn("WS: Session nicht gefunden", zap.String("id", fundusID[:10]+"…"))
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Session nicht gefunden", "relogin": true})
		return
	}

	conn, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		s.log.Warn("WebSocket Upgrade fehlgeschlagen", zap.Error(err))
		return
	}

	sess.addWS(conn) // zur Liste hinzufügen (mehrere WS pro Session erlaubt)

	// Geräteliste auffrischen (R599): Der Node trug sich bisher nur bei der
	// ANMELDUNG ein. Nach einem Abgleich, bei dem eine andere Fassung gewann,
	// oder nach einem Neustart fiel er wieder heraus – Nachrichten kamen dann
	// dort nicht mehr an. Eine offene Verbindung ist der beste Beleg dafür,
	// dass dieses Gerät gerade benutzt wird.
	go func() {
		defer func() { _ = recover() }()
		s.refreshKeyDirPeer(sess)
	}()

	s.log.Info("WebSocket verbunden", zap.String("fundusID", fundusID[:10]+"…"))

	// Verbindung offen halten bis Client trennt. Ping/Pong-Deadline, damit tote
	// Verbindungen (z.B. aus einem Reconnect-Sturm) nicht ewig eine Goroutine
	// blockieren und den Node überlasten.
	// Keepalive: Server pingt regelmäßig, Pong verlängert die Deadline. Deadline
	// großzügig (3min), damit gelegentlich verspätete Pongs die Verbindung nicht
	// killen.
	conn.SetReadDeadline(time.Now().Add(180 * time.Second))
	conn.SetPongHandler(func(string) error {
		conn.SetReadDeadline(time.Now().Add(180 * time.Second))
		return nil
	})
	s.safeGo("ws-ping", func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			sess.wsMu.Lock()
			active := false
			for _, c := range sess.wsConns {
				if c == conn {
					active = true
					break
				}
			}
			sess.wsMu.Unlock()
			if !active {
				return // Verbindung wurde entfernt
			}
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	})
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			s.log.Info("WebSocket getrennt", zap.String("fundusID", fundusID[:10]+"…"), zap.Error(err))
			break
		}
	}

	sess.removeWS(conn)
}

// =============================================================================
//  Session-Hilfsmethoden
// =============================================================================

// getSession gibt die aktive Session zurück.
// Vereinfacht: FundusID aus Query-Parameter oder erstem aktiven Eintrag.
func (s *Server) getSession(c *gin.Context) *Session {
	// SICHERHEIT: Session NUR über das HttpOnly-Session-Cookie. Früher ging es
	// auch per Header X-Fundus-ID / Query fundus_id – die FundusID ist aber
	// öffentlich (Partner-Ads, Keydir), damit konnte jeder fremde Sessions
	// übernehmen (Nachrichten lesen/senden, Profil ändern).
	// KEIN Fallback auf "erste aktive Session" — das würde ohne gültiges Cookie
	// eine fremde Session zurückgeben (Sicherheitsloch) und das Abmelden wirkungslos
	// machen. Ohne Identifikation gibt es keine Session.
	token, err := c.Cookie("fundus_session")
	if err != nil || token == "" {
		return nil
	}
	sessionMu.RLock()
	var sess *Session
	if fid := sessionTokens[token]; fid != "" {
		sess = sessionStore[fid]
	}
	sessionMu.RUnlock()
	if sess == nil {
		// Nach Neustart/Update: aus der verschlüsselten Ablage wiederherstellen.
		sess = s.restoreSession(c, token)
	}
	if sess != nil {
		sess.lastActive.Store(time.Now().Unix()) // Aktivität für die Präsenz
		s.pqMerken(sess.identity)                // R957: ML-DSA-Schlüssel der Wallet bereithalten
	}
	return sess
}

// =============================================================================
//  P2P-Adapter für Messenger
// =============================================================================

// p2pMessengerAdapter verbindet den Messenger mit dem P2P-Layer.
type p2pMessengerAdapter struct {
	node p2p.P2PNode
}

func (a *p2pMessengerAdapter) Publish(ctx context.Context, topic string, data []byte) error {
	return a.node.Publish(ctx, topic, data)
}

func (a *p2pMessengerAdapter) SetTopicHandler(topic string, handler func(data []byte)) {
	a.node.SetTopicHandler(topic, handler)
}

func (a *p2pMessengerAdapter) DeliverMessage(ctx context.Context, peerID, topicName string, payload []byte) bool {
	return a.node.DeliverMessage(ctx, peerID, topicName, payload)
}

// =============================================================================
//  TOTP 2FA Endpunkte
// =============================================================================

// totpStatus gibt zurück ob TOTP aktiviert ist.
// GET /api/v1/identity/2fa/status
func (s *Server) totpStatus(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "nicht angemeldet"})
		return
	}
	if sess.totp == nil {
		c.JSON(http.StatusOK, gin.H{"enabled": false, "configured": false})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"enabled":    sess.totp.IsEnabled(),
		"configured": true,
	})
}

// totpSetup startet den TOTP-Einrichtungs-Flow.
// Gibt Secret + otpauth-URL zurück (für QR-Code im Browser).
// POST /api/v1/identity/2fa/setup
func (s *Server) totpSetup(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "nicht angemeldet"})
		return
	}
	if sess.totp == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "TOTP-Manager nicht verfügbar"})
		return
	}
	setup, err := sess.totp.GenerateSetup(sess.identity.FundusID[:16] + "…")
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"secret_b32":   setup.SecretB32,
		"otp_auth_url": setup.OTPAuthURL,
		"instructions": "QR-Code in Authenticator-App scannen (Google Authenticator, Aegis, Bitwarden …), dann /2fa/enable mit erstem Code aufrufen",
	})
}

// totpEnable aktiviert TOTP nach erfolgreicher Verifikation.
// POST /api/v1/identity/2fa/enable  Body: { "code": "123456" }
func (s *Server) totpEnable(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "nicht angemeldet"})
		return
	}
	var req struct {
		Code string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := sess.totp.VerifyAndEnable(req.Code); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"enabled": true,
		"message": "2FA aktiviert – ab sofort beim Login erforderlich",
	})
}

// totpVerify prüft einen TOTP-Code (beim Login nach identityDerive).
// POST /api/v1/identity/2fa/verify  Body: { "code": "123456" }
func (s *Server) totpVerify(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "nicht angemeldet"})
		return
	}
	if sess.totp == nil || !sess.totp.IsEnabled() {
		// TOTP nicht aktiviert → kein zweiter Faktor nötig
		c.JSON(http.StatusOK, gin.H{"verified": true, "totp_required": false})
		return
	}
	var req struct {
		Code string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := sess.totp.Verify(req.Code); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error":         err.Error(),
			"totp_required": true,
		})
		return
	}
	sess.totpVerified = true
	c.JSON(http.StatusOK, gin.H{"verified": true, "totp_required": true})
}

// totpDisable deaktiviert TOTP (erfordert aktuellen Code).
// POST /api/v1/identity/2fa/disable  Body: { "code": "123456" }
func (s *Server) totpDisable(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "nicht angemeldet"})
		return
	}
	var req struct {
		Code string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := sess.totp.Disable(req.Code); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}
	sess.totpVerified = false
	c.JSON(http.StatusOK, gin.H{"disabled": true})
}

// =============================================================================
//  Wallet-Generierung via Web-UI
// =============================================================================

// walletGenerate generiert neue Seed-Wörter und leitet die Wallet-Adresse ab.
// Die Wörter werden nur im RAM dieser Response gehalten – nie persistiert.
// POST /api/v1/wallet/generate
func (s *Server) walletGenerate(c *gin.Context) {
	words, address, err := identity.GenerateWallet()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	// Adresse in Session merken (für confirm-Schritt)
	s.pendingWalletMu.Lock()
	s.pendingWallet = &pendingWalletState{Address: address, GeneratedAt: time.Now()}
	s.pendingWalletMu.Unlock()

	c.JSON(http.StatusOK, gin.H{
		"words":   words,
		"address": address,
		"note":    "Wörter JETZT aufschreiben – werden nur einmal angezeigt",
	})
}

// walletConfirm aktiviert die generierte Wallet (nach Bestätigung durch User).
// POST /api/v1/wallet/confirm
func (s *Server) walletConfirm(c *gin.Context) {
	s.pendingWalletMu.Lock()
	pw := s.pendingWallet
	s.pendingWallet = nil
	s.pendingWalletMu.Unlock()

	if pw == nil || time.Since(pw.GeneratedAt) > 10*time.Minute {
		c.JSON(http.StatusBadRequest, gin.H{"error": "kein ausstehender Wallet-Generierungsvorgang"})
		return
	}
	// Adresse bestätigen. Die Wallet wird aus den Seed-Wörtern abgeleitet
	// (in wallet.key Datei gespeichert), nicht zur Laufzeit in die Config geschrieben.
	c.JSON(http.StatusOK, gin.H{"activated": true, "address": pw.Address})
}

// walletRestore leitet eine Wallet aus bestehenden Seed-Wörtern ab.
// Gibt nur die Adresse zurück – kein Private Key.
// POST /api/v1/wallet/restore  Body: { "words": ["word1", ...] }
func (s *Server) walletRestore(c *gin.Context) {
	var req struct {
		Words []string `json:"words" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if len(req.Words) < 10 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "mindestens 10 Seed-Wörter erforderlich"})
		return
	}
	address, err := identity.DeriveAddressFromSeed(req.Words)
	// Wörter sofort aus Slice löschen (best-effort)
	for i := range req.Words {
		req.Words[i] = ""
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"address": address, "note": "Nur Adresse abgeleitet – kein Key gespeichert"})
}

type pendingWalletState struct {
	Address     string
	GeneratedAt time.Time
}

// identitySeedWords zeigt die Wallet-Seed-Wörter der angemeldeten Identität.
// Bewusste, sensible Aktion: nur für die eigene aktive Session, damit der Nutzer
// seine Wallet sichern/exportieren oder von einer externen Wallet senden kann.
// GET /api/v1/identity/seed
func (s *Server) identitySeedWords(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.identity == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}
	words := sess.identity.SeedWords()
	if len(words) == 0 {
		c.JSON(http.StatusOK, gin.H{"error": "Keine Seed-Wörter verfügbar (ältere Session – bitte neu anmelden)"})
		return
	}
	// Adresse DIESER Wörter (256 MiB, wie fnd-wallet) – bewusste Aktion, ~10 s.
	ownAddr, _ := identity.DeriveAddressFromSeed(words)
	linked := s.linkedAddress(sess.identity)
	c.JSON(http.StatusOK, gin.H{
		"words":          words,
		"chain_address":  ownAddr,
		"linked_address": linked,
		// Hinterlegte Wallet stammt aus ANDEREN Wörtern (z.B. Fee-Collector):
		// diese Login-Wörter öffnen dann NICHT die hinterlegte Wallet.
		"linked_differs": linked != "" && !strings.EqualFold(linked, ownAddr),
		"note":           "Diese Wörter sind dein Wallet-Zugang. Sicher aufbewahren, niemals teilen.",
	})
}

// contactsSync speichert die verschlüsselte Kontaktliste des angemeldeten
// Nutzers, gebunden an seine FundusID. Die Verschlüsselung passiert client-seitig
// NICHT — der Server verschlüsselt mit dem Session-Schlüssel (SelfEncrypt), damit
// nur diese Wallet die Liste lesen kann. Im P2P-Netz/Store abgelegt → an jedem
// Node wiederherstellbar.
// POST /api/v1/messenger/contacts/sync  Body: { contacts: [ {...}, ... ] }
func (s *Server) contactsSync(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.identity == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}
	var req struct {
		Contacts json.RawMessage `json:"contacts"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	// Mit dem eigenen Session-Schlüssel verschlüsseln (nur diese Wallet liest es).
	enc, err := sess.identity.SelfEncrypt([]byte(req.Contacts))
	if err != nil {
		s.internalError(c, err)
		return
	}
	fid := strings.ToLower(sess.identity.FundusID)
	rec := &storage.Record{
		ID:   "contacts:" + fid,
		Type: storage.RecordContacts,
		Data: map[string]any{"enc": hex.EncodeToString(enc), "owner": fid},
	}
	selbstSignieren(rec, sess.identity) // R955
	if err := s.store.Put(rec); err != nil {
		s.internalError(c, err)
		return
	}
	// Ins P2P-Netz propagieren (damit an anderen Nodes abrufbar).
	if s.node != nil {
		if raw, e := json.Marshal(rec); e == nil {
			_ = s.node.Publish(c.Request.Context(), "fundus.contacts", raw)
		}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// contactsLoad holt und entschlüsselt die Kontaktliste des angemeldeten Nutzers.
// GET /api/v1/messenger/contacts/load
func (s *Server) contactsLoad(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.identity == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}
	fid := strings.ToLower(sess.identity.FundusID)
	rec, err := s.store.Get(storage.RecordContacts, "contacts:"+fid)
	if err != nil || rec == nil {
		c.JSON(http.StatusOK, gin.H{"contacts": []any{}}) // noch keine gespeichert
		return
	}
	encHex, _ := rec.Data["enc"].(string)
	enc, err := hex.DecodeString(encHex)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"contacts": []any{}})
		return
	}
	plain, err := sess.identity.SelfDecrypt(enc)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"contacts": []any{}, "error": "Entschlüsselung fehlgeschlagen"})
		return
	}
	c.Data(http.StatusOK, "application/json", []byte(`{"contacts":`+string(plain)+`}`))
}

// emailDirPublish veröffentlicht (opt-in) die Zuordnung email → FundusID, damit
// andere per Email an den Nutzer senden können. Die Zuordnung ist mit der
// Identität signiert, sodass niemand eine fremde Email eintragen kann. Die
// eigentliche Schlüssel-Ableitung braucht weiter das Passwort — nur die
// Zuordnung wird öffentlich (der Nutzer entscheidet bewusst).
// POST /api/v1/identity/email-dir/publish
func (s *Server) emailDirPublish(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.identity == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}
	var req struct {
		Email string `json:"email" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	fid := strings.ToLower(sess.identity.FundusID)
	// Signatur über "email|fundusID" — beweist, dass der Inhaber der FundusID
	// diese Zuordnung selbst eingetragen hat.
	sig, err := sess.identity.Sign([]byte(email + "|" + fid))
	if err != nil {
		s.internalError(c, err)
		return
	}
	key := hex.EncodeToString(blake3EmailKey(email))
	rec := &storage.Record{
		ID:   "emaildir:" + key,
		Type: storage.RecordEmailDir,
		Data: map[string]any{
			"email": email, "fundus_id": fid,
			"pub_key": sess.identity.PublicKeyHex, "sig": sig,
		},
	}
	if err := s.store.Put(rec); err != nil {
		if errors.Is(err, storage.ErrAbgelehnt) { // R955
			c.JSON(http.StatusConflict, gin.H{"error": "Diese E-Mail-Adresse ist im Verzeichnis bereits einem anderen Konto zugeordnet."})
			return
		}
		s.internalError(c, err)
		return
	}
	if s.node != nil {
		if raw, e := json.Marshal(rec); e == nil {
			_ = s.node.Publish(c.Request.Context(), "fundus.emaildir", raw)
		}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "fundus_id": fid})
}

// emailDirLookup schlägt die FundusID + Public Key zu einer Email nach.
// GET /api/v1/identity/email-dir/lookup?email=...
func (s *Server) emailDirLookup(c *gin.Context) {
	email := strings.ToLower(strings.TrimSpace(c.Query("email")))
	if email == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email fehlt"})
		return
	}
	key := hex.EncodeToString(blake3EmailKey(email))
	rec, err := s.store.Get(storage.RecordEmailDir, "emaildir:"+key)
	if err != nil || rec == nil {
		c.JSON(http.StatusOK, gin.H{"found": false})
		return
	}
	fid, _ := rec.Data["fundus_id"].(string)
	pub, _ := rec.Data["pub_key"].(string)
	c.JSON(http.StatusOK, gin.H{"found": true, "fundus_id": fid, "pub_key": pub})
}

// blake3EmailKey erzeugt einen stabilen Schlüssel aus einer Email (damit die
// Email nicht im Klartext als DB-Key steht, aber deterministisch nachschlagbar ist).
func blake3EmailKey(email string) []byte {
	h := identity.Blake3Sum256([]byte("fundus-emaildir:" + email))
	return h[:16]
}

// mailboxDeposit legt eine (bereits Ende-zu-Ende-verschlüsselte) Nachricht in
// der Offline-Mailbox des Empfängers ab. So bleibt sie auf dem Node, bis der
// Empfänger sich (hier oder auf einem anderen Node) einloggt und sie abholt.
// POST /api/v1/messenger/mailbox/deposit  Body: { recipient_id, envelope }
func (s *Server) mailboxDeposit(c *gin.Context) {
	var req struct {
		RecipientID string          `json:"recipient_id" binding:"required"`
		Envelope    json.RawMessage `json:"envelope"      binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	rid := strings.ToLower(req.RecipientID)
	// Eindeutige ID pro Nachricht (Zeitstempel + Zufall), gruppiert nach Empfänger.
	var rnd [8]byte
	_, _ = crand.Read(rnd[:])
	msgID := "mailbox:" + rid + ":" + strconv.FormatInt(time.Now().UnixNano(), 36) + hex.EncodeToString(rnd[:])
	rec := &storage.Record{
		ID:   msgID,
		Type: storage.RecordMailbox,
		Data: map[string]any{"recipient": rid, "envelope": string(req.Envelope), "ts": time.Now().Unix()},
	}
	if err := s.store.Put(rec); err != nil {
		s.internalError(c, err)
		return
	}
	if s.node != nil {
		if raw, e := json.Marshal(rec); e == nil {
			_ = s.node.Publish(c.Request.Context(), "fundus.mailbox", raw)
		}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// mailboxFetch holt alle wartenden Nachrichten der angemeldeten Identität und
// entfernt sie danach aus der Mailbox (zugestellt = weg, kein ewiges Rumliegen).
// GET /api/v1/messenger/mailbox/fetch
func (s *Server) mailboxFetch(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.identity == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "fetched": s.drainMailbox(sess)})
}

// drainMailbox verarbeitet die Postfach-Einträge einer Sitzung serverseitig
// (entschlüsseln, Verlauf, Live-Zustellung, Push) und entfernt sie danach.
func (s *Server) drainMailbox(sess *Session) int {
	if sess == nil || sess.identity == nil || sess.messenger == nil {
		return 0
	}
	fid := strings.ToLower(sess.identity.FundusID)
	prefix := "mailbox:" + fid + ":"
	all, _ := s.store.ListPrefix(storage.RecordMailbox, prefix) // nur eigene (R613)
	count := 0
	for _, r := range all {
		if r == nil || !strings.HasPrefix(r.ID, prefix) {
			continue // nur Nachrichten für diese FundusID
		}
		if drainedMailboxSeen(r.ID) {
			continue
		}
		if env, ok := r.Data["envelope"].(string); ok {
			// Doppelte (direkt + Postfach) verwirft der Verlauf anhand der ID.
			sess.messenger.InjectIncoming([]byte(env))
			count++
		}
	}
	return count
}

// depositMailbox legt eine verschlüsselte Nachricht/Quittung ins Postfach des
// Empfängers und verteilt sie im Netz (Weg ohne direkte Verbindung).
func (s *Server) depositMailbox(ctx context.Context, recipientID string, msg *messenger.Message) {
	if msg == nil || recipientID == "" {
		return
	}
	env, err := json.Marshal(msg)
	if err != nil {
		return
	}
	rid := strings.ToLower(recipientID)
	var rnd [8]byte
	_, _ = crand.Read(rnd[:])
	mbRec := &storage.Record{
		ID:   "mailbox:" + rid + ":" + strconv.FormatInt(time.Now().UnixNano(), 36) + hex.EncodeToString(rnd[:]),
		Type: storage.RecordMailbox,
		Data: map[string]any{"recipient": rid, "envelope": string(env), "ts": time.Now().Unix()},
	}
	_ = s.store.Put(mbRec)
	if s.node != nil {
		if raw, me := json.Marshal(mbRec); me == nil {
			_ = s.node.Publish(ctx, "fundus.mailbox", raw)
		}
	}
}

var mailboxPumpOnce sync.Once

// mailboxPumpLoop holt alle 10 s die Postfächer aller angemeldeten Nutzer ab –
// unabhängig davon, welche Seite (oder ob überhaupt eine) offen ist. Früher nur
// beim Öffnen des Messengers: Nachrichten/Quittungen aus anderen Netzen (die
// nur übers Postfach kommen) samt Push blieben bis dahin liegen.
func (s *Server) mailboxPumpLoop() {
	// Ein Fehler in dieser Dauerschleife darf den Node nicht beenden: Sie läuft
	// in einer eigenen Goroutine, dort beendet ein Absturz sonst den ganzen
	// Prozess – der Node wäre dann von außen gar nicht mehr erreichbar (R587).
	defer func() {
		if r := recover(); r != nil {
			if s.log != nil {
				s.log.Error("Postfach-Schleife abgebrochen", zap.Any("grund", r))
			}
			time.Sleep(30 * time.Second)
			go s.mailboxPumpLoop() // neu starten
		}
	}()
	// 30 s statt 10 s (R588): Seit das Postfach netzweit gespeichert wird,
	// kostet ein Durchlauf spürbar Zeit. Echtzeit läuft über die direkte
	// Zustellung – das hier ist nur der Ersatzweg.
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for range t.C {
		sessionMu.RLock()
		byFID := make(map[string]*Session, len(sessionStore))
		for _, ss := range sessionStore {
			if ss != nil && ss.identity != nil && ss.messenger != nil {
				byFID[strings.ToLower(ss.identity.FundusID)] = ss
			}
		}
		sessionMu.RUnlock()
		if len(byFID) == 0 {
			continue
		}
		// Verlaufsabgleich: verteilte Einträge der eigenen Nodes übernehmen.
		for _, ss := range byFID {
			s.drainHistSync(ss)
		}
		// Je angemeldetem Nutzer NUR dessen Postfach lesen (R614): Seit die
		// Einträge netzweit gespeichert werden, war ein Volldurchlauf über
		// alle Postfächer des Netzes der größte Speicherposten auf dem Pi.
		cutoff := time.Now().Add(-7 * 24 * time.Hour)
		injected := 0
		for fid, ss := range byFID {
			if injected >= 50 {
				break // je Durchlauf höchstens 50 – der Rest folgt in 30 s
			}
			all, _ := s.store.ListPrefix(storage.RecordMailbox, "mailbox:"+fid+":")
			for _, r := range all {
				if injected >= 50 {
					break
				}
				if r == nil || r.Data == nil || r.CreatedAt.Before(cutoff) {
					continue // zu alt: längst zugestellt oder verfallen
				}
				if drainedMailboxSeen(r.ID) {
					continue // auf diesem Node schon verarbeitet
				}
				if env, ok := r.Data["envelope"].(string); ok {
					ss.messenger.InjectIncoming([]byte(env))
					injected++
				}
				// NICHT löschen (R582): Wer sich auf mehreren Nodes anmeldet,
				// bekäme die Nachricht sonst nur auf dem Node, der sie zuerst
				// abholt. Doppelte fängt der Verlauf dauerhaft ab; aufgeräumt
				// wird über die Vorhaltezeit (TTLMailboxDays).
			}
		}
		if injected > 0 {
			debug.FreeOSMemory() // Speicher der Entschlüsselungen zurückgeben
		}
	}
}

// keyDirPublish veröffentlicht den X25519-Public-Key der angemeldeten Identität,
// gebunden an ihre FundusID. Damit kann JEDER an diese Adresse verschlüsselt
// senden, ohne den Key vorher kennen zu müssen (Keyserver-Prinzip). Signiert,
// damit niemand einen fremden Key eintragen kann.
// POST /api/v1/identity/keydir/publish  (nutzt die Session)
func (s *Server) keyDirPublish(c *gin.Context) {
	sess := s.getSession(c)
	if sess == nil || sess.identity == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Nicht angemeldet"})
		return
	}
	fid := strings.ToLower(sess.identity.FundusID)
	x25519 := sess.identity.X25519PublicKeyHex()
	sig, err := sess.identity.Sign([]byte(fid + "|" + x25519))
	if err != nil {
		s.internalError(c, err)
		return
	}
	kdata := map[string]any{"fundus_id": fid, "x25519": x25519, "ed25519": sess.identity.PublicKeyHex, "sig": sig}
	keydirKEMSetzen(kdata, sess.identity) // R963
	if old, e := s.store.Get(storage.RecordKeyDir, "keydir:"+fid); e == nil && old != nil && old.Data != nil {
		for _, k := range []string{"peers", "peer_id", "home_peer", "wallet_address", "wsig"} {
			if v, ok := old.Data[k]; ok {
				kdata[k] = v
			}
		}
	}
	if s.node != nil {
		keydirAddPeer(kdata, s.node.ID().String()) // eigenen Node eintragen (R586)
	}
	rec := &storage.Record{
		ID:   "keydir:" + fid,
		Type: storage.RecordKeyDir,
		Data: kdata,
	}
	if err := s.store.Put(rec); err != nil {
		s.internalError(c, err)
		return
	}
	if s.node != nil {
		if raw, e := json.Marshal(rec); e == nil {
			_ = s.node.Publish(c.Request.Context(), "fundus.keydir", raw)
		}
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// keyDirLookup liefert den X25519-PubKey zu einer FundusID (zum Verschlüsseln).
// GET /api/v1/identity/keydir/lookup?fundus_id=0x...
func (s *Server) keyDirLookup(c *gin.Context) {
	fid := strings.ToLower(strings.TrimSpace(c.Query("fundus_id")))
	if fid == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "fundus_id fehlt"})
		return
	}
	rec, err := s.store.Get(storage.RecordKeyDir, "keydir:"+fid)
	if err != nil || rec == nil {
		c.JSON(http.StatusOK, gin.H{"found": false})
		return
	}
	x, _ := rec.Data["x25519"].(string)
	ed, _ := rec.Data["ed25519"].(string)
	c.JSON(http.StatusOK, gin.H{"found": true, "x25519": x, "ed25519": ed})
}

// ensureKeyDir stellt sicher, dass der X25519-PubKey der Session im Verzeichnis
// steht. Wird bei JEDEM Session-Zugriff aufgerufen (nicht nur beim Ableiten),
// damit auch Cookie-Logins (ohne erneutes identityDerive) ihren Key publizieren.
func (s *Server) ensureKeyDir(c *gin.Context, id *identity.Identity) {
	if id == nil {
		return
	}
	fid := strings.ToLower(id.FundusID)
	chain := strings.ToLower(id.ChainAddr())
	// Beide Einträge prüfen (fundus_id UND wallet_address). Nur wenn BEIDE schon
	// da sind, ist nichts zu tun — sonst wurde z.B. bei einem alten Login nur der
	// fundus_id-Eintrag geschrieben und die wallet_address fehlt.
	// Prüfen, ob die Einträge existieren UND den AKTUELLEN X25519-Key enthalten.
	// Ein Eintrag mit veraltetem Key (z.B. nach Key-Wechsel) muss NEU geschrieben
	// werden — sonst holen Sender per Peer-Request den alten Key und die
	// Entschlüsselung scheitert ("message authentication failed").
	curX := id.X25519PublicKeyHex()
	curKEM := id.MLKEMPublicKeyHex() // R963: fehlt er im Eintrag, wird neu geschrieben
	myPeerID := ""
	if s.node != nil {
		myPeerID = s.node.ID().String()
	}
	fidOK, chainOK := false, false
	// Heim-Node: einmal festgelegt, nie überschrieben (Hybrid-Datenzugriff).
	// peer_id bleibt "wo bin ich gerade" (direkte Zustellung), home_peer ist
	// "wo liegen meine Daten".
	homePeer := ""
	if rec, e := s.store.Get(storage.RecordKeyDir, "keydir:"+fid); e == nil && rec != nil {
		hp, _ := rec.Data["home_peer"].(string)
		pid, _ := rec.Data["peer_id"].(string)
		homePeer = hp
		if homePeer == "" {
			homePeer = pid // Altbestand: bisheriger Node gilt als Heim
		}
		if stored, _ := rec.Data["x25519"].(string); stored == curX && hp != "" && pid == myPeerID && recText(rec, "mlkem") == curKEM {
			// R955: Wallet-Adresse muss unterschrieben im Eintrag stehen.
			fidOK = chain == "" || chain == fid || keydirWalletBelegt(rec, fid, chain)
		}
	} else if kd, ok := s.node.(interface {
		RequestKeyDir(ctx context.Context, addr string) []byte
	}); ok && s.node != nil {
		// Erster Login an diesem Node: Heim-Node im Netz nachfragen, damit ein
		// Gast-Node sich nicht selbst zum Heim macht (max. 2 s, einmalig).
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if raw := kd.RequestKeyDir(ctx, fid); len(raw) > 0 {
			var nr storage.Record
			if json.Unmarshal(raw, &nr) == nil {
				if hp, _ := nr.Data["home_peer"].(string); hp != "" {
					homePeer = hp
				} else if pid, _ := nr.Data["peer_id"].(string); pid != "" {
					homePeer = pid
				}
			}
		}
		cancel()
	}
	if homePeer == "" {
		homePeer = myPeerID // neuer Nutzer: dieser Node ist sein Heim
	}
	if chain == "" || chain == fid {
		chainOK = true // keine separate Chain-Adresse nötig
	} else if rec, e := s.store.Get(storage.RecordKeyDir, "keydir:"+chain); e == nil && rec != nil {
		if stored, _ := rec.Data["x25519"].(string); stored == curX && recText(rec, "csig") != "" && recText(rec, "mlkem") == curKEM {
			chainOK = true
		}
	}
	if fidOK && chainOK {
		return
	}
	x25519 := id.X25519PublicKeyHex()
	sig, serr := id.Sign([]byte(fid + "|" + x25519))
	if serr != nil {
		s.log.Warn("ensureKeyDir: Signatur fehlgeschlagen", zap.Error(serr))
		return
	}
	// Bestehende Geräte-Liste übernehmen und den eigenen Node ergänzen (R586):
	// Früher überschrieb jede Anmeldung den Eintrag – Nachrichten kamen dann
	// nur noch beim zuletzt benutzten Node an.
	wsig, csig := keydirUnterschriften(id, fid, chain) // R955
	kdata := map[string]any{"fundus_id": fid, "x25519": x25519, "ed25519": id.PublicKeyHex, "sig": sig,
		"home_peer": homePeer}
	keydirKEMSetzen(kdata, id) // R963
	if wsig != "" {
		kdata["wallet_address"], kdata["wsig"] = chain, wsig
	}
	if old, e := s.store.Get(storage.RecordKeyDir, "keydir:"+fid); e == nil && old != nil && old.Data != nil {
		if arr, ok := old.Data["peers"]; ok {
			kdata["peers"] = arr
		}
		if pid, ok := old.Data["peer_id"].(string); ok {
			kdata["peer_id"] = pid
		}
	}
	keydirAddPeer(kdata, myPeerID)
	krec := &storage.Record{
		ID:   "keydir:" + fid,
		Type: storage.RecordKeyDir,
		// wallet_address: damit Überweisungen an eine Fundus-ID in die Wallet-
		// Adresse übersetzt werden können (resolvePayee).
		Data: kdata,
	}
	if perr := s.store.Put(krec); perr != nil {
		s.log.Warn("ensureKeyDir: Put fehlgeschlagen", zap.Error(perr))
		return
	}
	// Zusätzlich unter der Chain-/Wallet-Adresse ablegen, damit man den Empfänger
	// auch über die im Wallet-Badge angezeigte Adresse (wallet_address) findet —
	// nicht nur über die fundus_id. Beide sind "die Adresse" derselben Person.
	var crecRaw []byte
	if chain != "" && chain != fid && wsig != "" && csig != "" {
		crec := &storage.Record{
			ID:   "keydir:" + chain,
			Type: storage.RecordKeyDir,
			Data: map[string]any{"fundus_id": fid, "x25519": x25519, "ed25519": id.PublicKeyHex, "sig": sig, "peer_id": myPeerID, "home_peer": homePeer,
				"wsig": wsig, "csig": csig},
		}
		keydirKEMSetzen(crec.Data, id) // R963
		_ = s.store.Put(crec)
		crecRaw, _ = json.Marshal(crec)
		if s.node != nil {
			node := s.node
			go func() {
				if raw, e := json.Marshal(crec); e == nil {
					_ = node.Publish(context.Background(), "fundus.keydir", raw)
				}
			}()
		}
	}
	s.log.Info("keydir-Eintrag sichergestellt", zap.String("fid", fid[:10]+"…"), zap.String("chain", chain))

	// DHT-Put + Broadcast ASYNCHRON (in Goroutine): DHTput blockiert bei wenigen
	// Nodes teils viele Sekunden — das darf /identity/me (das ensureKeyDir bei
	// jedem Aufruf ausführt) NICHT aufhalten, sonst hängt der ganze Login-Fluss.
	if s.node != nil {
		node := s.node
		go func() {
			if raw, e := json.Marshal(krec); e == nil {
				_ = node.DHTput(context.Background(), "/fundus/keydir/"+fid, raw)
				if len(crecRaw) > 0 { // R955: unter der Wallet-Adresse deren eigener Eintrag
					_ = node.DHTput(context.Background(), "/fundus/keydir/"+chain, crecRaw)
				}
			}
		}()
	}
	if s.node != nil {
		if raw, e := json.Marshal(krec); e == nil {
			_ = s.node.Publish(c.Request.Context(), "fundus.keydir", raw)
		}
	}
}

// runOutboxWorker stellt wartende Nachrichten zu, sobald der Empfänger-PubKey
// verfügbar wird (der Empfänger also erstmals online geht). Dezentrales
// Store-and-Forward: Nachrichten an noch-nie-online Empfänger gehen nicht
// verloren, sondern warten beim Sender und werden nachträglich zugestellt.
func (s *Server) runOutboxWorker() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		s.processOutbox()
	}
}

func (s *Server) processOutbox() {
	if s.store == nil {
		return
	}
	all, _ := s.store.List(storage.RecordOutbox)
	for _, r := range all {
		recipient, _ := r.Data["recipient"].(string)
		senderFid, _ := r.Data["sender"].(string)
		if recipient == "" || senderFid == "" {
			_ = s.store.Delete(storage.RecordOutbox, r.ID)
			continue
		}
		// Ist der Empfänger-PubKey inzwischen da (lokal oder via DHT)?
		var pubX, fundusID string
		if krec, e := s.store.Get(storage.RecordKeyDir, "keydir:"+recipient); e == nil && krec != nil {
			pubX, _ = krec.Data["x25519"].(string)
			fundusID, _ = krec.Data["fundus_id"].(string)
		}
		if pubX == "" && s.node != nil {
			// Direkt bei Peers nachfragen (Haupt-Weg), DHT als Fallback.
			raw := s.node.RequestKeyDir(context.Background(), recipient)
			if len(raw) == 0 {
				raw, _ = s.node.DHTget(context.Background(), "/fundus/keydir/"+recipient)
			}
			if dr := s.keydirAusNetz(raw, recipient); dr != nil { // R955: geprüft
				pubX, _ = dr.Data["x25519"].(string)
				fundusID, _ = dr.Data["fundus_id"].(string)
			}
		}
		if pubX == "" {
			continue // noch nicht erreichbar, später erneut versuchen
		}
		// Absender-Session finden (muss noch aktiv sein, um zu signieren/senden).
		sessionMu.RLock()
		sess := sessionStore[senderFid]
		sessionMu.RUnlock()
		if sess == nil || sess.messenger == nil {
			continue // Absender gerade nicht angemeldet — später erneut
		}
		if fundusID == "" {
			fundusID = recipient
		}
		text, _ := r.Data["text"].(string)
		msgType, _ := r.Data["msg_type"].(string)
		var err error
		if msgType == "file" {
			fh, _ := r.Data["file_hash"].(string)
			fn, _ := r.Data["file_name"].(string)
			_, err = sess.messenger.SendFile(context.Background(), strings.ToLower(fundusID), pubX, fh, fn, "", 0)
		} else {
			_, err = sess.messenger.Send(context.Background(), strings.ToLower(fundusID), pubX, text)
		}
		if err == nil {
			_ = s.store.Delete(storage.RecordOutbox, r.ID)
			s.log.Info("Wartende Nachricht zugestellt", zap.String("to", recipient[:10]+"…"))
		}
	}
}

// safeGo startet eine Goroutine mit Panic-Schutz: ein Panic in Hintergrund-
// Arbeit (DHT-Put, Publish, Ping) darf NIEMALS den ganzen Node crashen — sonst
// gehen alle Sessions verloren (RAM) und alle Nutzer sind ausgeloggt.
func (s *Server) safeGo(name string, fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				s.log.Error("Goroutine-Panic abgefangen", zap.String("wo", name), zap.Any("panic", r))
			}
		}()
		fn()
	}()
}

// messengerICE liefert die ICE-Server für WebRTC-Anrufe: STUN (öffentlich) plus
// optional ein TURN-Server aus der Node-Konfiguration. Ohne TURN kommen Anrufe
// nicht zustande, wenn beide Seiten hinter strengem NAT sitzen (z.B. beide im
// Mobilfunk) – dann vermittelt TURN die Medienströme.
// GET /api/v1/messenger/ice
func (s *Server) messengerICE(c *gin.Context) {
	servers := []gin.H{{"urls": []string{"stun:stun.l.google.com:19302"}}}
	if s.cfg != nil && len(s.cfg.TurnURLs) > 0 {
		t := gin.H{"urls": s.cfg.TurnURLs}
		if s.cfg.TurnUser != "" {
			t["username"] = s.cfg.TurnUser
			t["credential"] = s.cfg.TurnPass
		}
		servers = append(servers, t)
	}
	c.JSON(http.StatusOK, gin.H{"iceServers": servers, "turn": s.cfg != nil && len(s.cfg.TurnURLs) > 0})
}

// drainedMailbox merkt sich, welche Postfach-Einträge dieser Node schon
// verarbeitet hat. Gelöscht werden sie nicht mehr – andere Nodes desselben
// Nutzers brauchen sie ebenfalls.
var (
	drainedMailboxMu sync.Mutex
	drainedMailbox   = map[string]int64{}
)

func drainedMailboxSeen(id string) bool {
	now := time.Now().Unix()
	drainedMailboxMu.Lock()
	defer drainedMailboxMu.Unlock()
	if _, ok := drainedMailbox[id]; ok {
		return true
	}
	drainedMailbox[id] = now
	if len(drainedMailbox) > 20000 { // alte Einträge ausdünnen
		for k, t := range drainedMailbox {
			if now-t > 7*24*3600 {
				delete(drainedMailbox, k)
			}
		}
	}
	return false
}

// ── Verlaufsabgleich zwischen den eigenen Nodes (R584) ──────────────────────
// Der Verlauf liegt je Node lokal. Wer sich auf mehreren eigenen Nodes
// anmeldet – zuhause und über die öffentliche Adresse – sah dort jeweils nur,
// was dieser Node selbst mitbekommen hat. Jeder Eintrag wird deshalb zusätzlich
// VERSCHLÜSSELT verteilt; nur wer mit demselben Konto angemeldet ist, kann ihn
// öffnen. Doppelte fängt der Verlauf über die Kennung ab (R582).

// shareHistoryEntry verteilt einen Verlaufseintrag an die eigenen Nodes.
func (s *Server) shareHistoryEntry(sess *Session, e messenger.HistoryEntry) {
	if sess == nil || sess.history == nil || sess.identity == nil || e.ID == "" {
		return
	}
	blob, err := sess.history.SealEntry(e)
	if err != nil {
		return
	}
	// Im Hintergrund: Das Verteilen im Netz darf das Senden nicht aufhalten.
	go s.publishHistEntry(sess, e, blob)
}

func (s *Server) publishHistEntry(sess *Session, e messenger.HistoryEntry, blob string) {
	defer func() { _ = recover() }()
	fid := strings.ToLower(sess.identity.FundusID)
	// SOFORT an die eigenen anderen Nodes (R598): Die Nachricht selbst geht an
	// die Nodes des EMPFÄNGERS – das zweite eigene Gerät erfuhr davon bisher
	// erst über den Abgleich, also mit bis zu 30 Sekunden Verzögerung.
	go s.sendHistToOwnNodes(fid, blob)
	rec := &storage.Record{
		ID:        "hist:" + fid + ":" + strings.ToLower(e.ID),
		Type:      storage.RecordHistSync,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
		Data:      map[string]any{"fid": fid, "blob": blob, "ts": time.Now().Unix()},
	}
	if s.store.Put(rec) != nil {
		return
	}
	if s.node != nil {
		if raw, err := json.Marshal(rec); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = s.node.Publish(ctx, p2p.TopicHistSync, raw)
			cancel()
		}
	}
}

// drainHistSync übernimmt verteilte Verlaufseinträge in den lokalen Verlauf.
func (s *Server) drainHistSync(sess *Session) int {
	if sess == nil || sess.history == nil || sess.identity == nil || s.store == nil {
		return 0
	}
	prefix := "hist:" + strings.ToLower(sess.identity.FundusID) + ":"
	recs, err := s.store.ListPrefix(storage.RecordHistSync, prefix)
	if err != nil {
		return 0
	}
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	n := 0
	for _, r := range recs {
		if r == nil || r.DeletedAt != nil || r.Data == nil || !strings.HasPrefix(r.ID, prefix) {
			continue
		}
		if r.CreatedAt.Before(cutoff) {
			continue // alte Einträge sind längst übernommen
		}
		if drainedMailboxSeen("h" + r.ID) { // auf diesem Node schon geprüft
			continue
		}
		blob, _ := r.Data["blob"].(string)
		if blob == "" {
			continue
		}
		e, err := sess.history.OpenEntry(blob)
		if err != nil || e.ID == "" || sess.history.Known(e.ID) {
			continue
		}
		if neu, _ := sess.history.AppendIfNew(e); neu {
			n++
			// Sofort ins offene Fenster schieben (R597): Bisher landete der
			// Eintrag nur im Verlauf – auf dem zweiten Gerät erschien die
			// eigene Nachricht erst nach einem Neuladen.
			sess.broadcastWS(gin.H{
				"type":      "hist",
				"id":        e.ID,
				"peer_id":   e.PeerID,
				"outgoing":  e.Outgoing,
				"text":      e.Text,
				"file_hash": e.FileHash,
				"file_name": e.FileName,
				"file_size": e.FileSize,
				"mime_type": e.Mime,
				"ts":        e.Timestamp,
				"decrypted": true,
			})
		}
	}
	return n
}

// ── Mehrere Geräte je Konto (R586) ──────────────────────────────────────────
// Das Schlüsselverzeichnis führt eine Liste der Nodes, auf denen ein Konto
// angemeldet ist. Früher überschrieb jede Anmeldung den Eintrag, sodass
// Nachrichten nur beim zuletzt benutzten Node ankamen.

const keydirPeerMaxAgeDays = 30 // länger nicht benutzte Geräte fallen heraus

// keydirPeers liefert alle bekannten Nodes eines Kontos (neueste zuerst).
func keydirPeers(d map[string]any) []string {
	if d == nil {
		return nil
	}
	out := make([]string, 0, 4)
	seen := map[string]bool{}
	add := func(pid string) {
		if pid != "" && !seen[pid] {
			seen[pid] = true
			out = append(out, pid)
		}
	}
	if arr, ok := d["peers"].([]any); ok {
		for _, v := range arr {
			if m, ok := v.(map[string]any); ok {
				pid, _ := m["peer_id"].(string)
				if ts, ok := toFloatOK(m["ts"]); ok && time.Since(time.Unix(int64(ts), 0)) > keydirPeerMaxAgeDays*24*time.Hour {
					continue // zu lange nicht gesehen
				}
				add(pid)
			}
		}
	}
	if pid, ok := d["peer_id"].(string); ok {
		add(pid) // Altbestand bzw. zuletzt benutzter Node
	}
	return out
}

// keydirAddPeer trägt den eigenen Node in die Liste ein bzw. frischt ihn auf.
func keydirAddPeer(d map[string]any, myPeer string) {
	if d == nil || myPeer == "" {
		return
	}
	now := time.Now().Unix()
	list := make([]any, 0, 4)
	if arr, ok := d["peers"].([]any); ok {
		for _, v := range arr {
			m, ok := v.(map[string]any)
			if !ok {
				continue
			}
			pid, _ := m["peer_id"].(string)
			if pid == "" || pid == myPeer {
				continue
			}
			if ts, ok := toFloatOK(m["ts"]); ok && time.Since(time.Unix(int64(ts), 0)) > keydirPeerMaxAgeDays*24*time.Hour {
				continue
			}
			list = append(list, m)
		}
	}
	// Bisherigen Einzeleintrag übernehmen (Altbestand).
	if pid, ok := d["peer_id"].(string); ok && pid != "" && pid != myPeer {
		found := false
		for _, v := range list {
			if m, ok := v.(map[string]any); ok {
				if p, _ := m["peer_id"].(string); p == pid {
					found = true
				}
			}
		}
		if !found {
			list = append(list, map[string]any{"peer_id": pid, "ts": now})
		}
	}
	list = append(list, map[string]any{"peer_id": myPeer, "ts": now})
	if len(list) > 8 { // höchstens 8 Geräte
		list = list[len(list)-8:]
	}
	d["peers"] = list
	d["peer_id"] = myPeer // zuletzt benutzter Node (Rückwärtskompatibilität)
}

// ── Verlaufseintrag direkt an die eigenen Nodes (R598) ──────────────────────

const histSyncProtocol = "/fundus/histsync/1.0.0"

type histSyncMsg struct {
	FID  string `json:"fid"`
	Blob string `json:"blob"`
}

// sendHistToOwnNodes stellt den Eintrag parallel an alle eigenen Nodes zu.
func (s *Server) sendHistToOwnNodes(fid, blob string) {
	defer func() { _ = recover() }()
	if s.node == nil || s.store == nil {
		return
	}
	rec, err := s.store.Get(storage.RecordKeyDir, "keydir:"+fid)
	if err != nil || rec == nil {
		return
	}
	body, err := json.Marshal(histSyncMsg{FID: fid, Blob: blob})
	if err != nil {
		return
	}
	me := s.node.ID().String()
	var wg sync.WaitGroup
	for _, pid := range keydirPeers(rec.Data) {
		if pid == "" || pid == me {
			continue // der eigene Node hat den Eintrag schon
		}
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			defer func() { _ = recover() }()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = s.node.SendAndReceive(ctx, p, histSyncProtocol, body)
		}(pid)
	}
	wg.Wait()
}

// registerHistSyncProtocol nimmt Verlaufseinträge der eigenen Nodes entgegen.
func (s *Server) registerHistSyncProtocol() {
	if s.node == nil {
		return
	}
	s.node.RegisterProtocol(histSyncProtocol, func(peerID string, data []byte) []byte {
		var m histSyncMsg
		if json.Unmarshal(data, &m) != nil || m.FID == "" || m.Blob == "" {
			return []byte(`{"ok":false}`)
		}
		sessionMu.RLock()
		sess := sessionStore[strings.ToLower(m.FID)]
		sessionMu.RUnlock()
		// Nur verwertbar, wenn dieses Konto hier angemeldet ist – nur dann
		// existiert der Schlüssel zum Öffnen. Sonst holt der Abgleich es nach.
		if sess == nil || sess.history == nil {
			return []byte(`{"ok":false}`)
		}
		e, err := sess.history.OpenEntry(m.Blob)
		if err != nil || e.ID == "" || sess.history.Known(e.ID) {
			return []byte(`{"ok":true}`)
		}
		if neu, _ := sess.history.AppendIfNew(e); neu {
			sess.broadcastWS(gin.H{
				"type": "hist", "id": e.ID, "peer_id": e.PeerID, "outgoing": e.Outgoing,
				"text": e.Text, "file_hash": e.FileHash, "file_name": e.FileName,
				"file_size": e.FileSize, "mime_type": e.Mime, "ts": e.Timestamp,
				"decrypted": true,
			})
		}
		return []byte(`{"ok":true}`)
	})
}

// refreshKeyDirPeer trägt diesen Node (erneut) in die Geräteliste des Kontos
// ein und verteilt den Eintrag. Ohne Änderung wird nichts geschrieben.
func (s *Server) refreshKeyDirPeer(sess *Session) {
	if sess == nil || sess.identity == nil || s.node == nil || s.store == nil {
		return
	}
	fid := strings.ToLower(sess.identity.FundusID)
	rec, err := s.store.Get(storage.RecordKeyDir, "keydir:"+fid)
	if err != nil || rec == nil || rec.Data == nil {
		return // noch kein Eintrag – den legt die Anmeldung an
	}
	me := s.node.ID().String()
	for _, pid := range keydirPeers(rec.Data) {
		if pid == me {
			return // schon eingetragen
		}
	}
	keydirAddPeer(rec.Data, me)
	rec.UpdatedAt = time.Now()
	if s.store.Put(rec) != nil {
		return
	}
	if raw, e := json.Marshal(rec); e == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = s.node.Publish(ctx, "fundus.keydir", raw)
		cancel()
	}
	if s.log != nil {
		s.log.Info("Gerät in die Liste eingetragen", zap.String("node", me))
	}
}
