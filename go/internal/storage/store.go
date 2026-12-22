package storage

import (
	"errors"
	"os"
	"strings"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	datastore "github.com/ipfs/go-datastore"
	"github.com/ipfs/go-datastore/query"
	leveldb "github.com/ipfs/go-ds-leveldb"
	"github.com/libp2p/go-libp2p/core/peer"
	"go.uber.org/zap"
)

// RecordType klassifiziert den Inhalt eines Eintrags.
type RecordType string

const (
	RecordListing        RecordType = "listing"          // Ware oder Dienstleistung
	RecordCertificate    RecordType = "certificate"       // Zertifikat oder Token
	RecordEnergy         RecordType = "energy"            // Energie-Token (Smartmeter)
	RecordJob            RecordType = "job"               // Job-Inserat
	RecordPartnerProfile RecordType = "partner_profile"
	RecordPartnerSalt    RecordType = "partner_salt"
	RecordPartnerAd      RecordType = "partner_ad"
	RecordPartnerSearchAd RecordType = "partner_search_ad" // opt-in Suchindex (Klartext-Kategorien)
	RecordContacts       RecordType = "contacts"          // verschlüsselte Kontaktliste (an FundusID gebunden)
	RecordAddressBook    RecordType = "address_book"      // lokales Wallet-Adressbuch (NICHT im Netz geteilt)
	RecordEmailDir       RecordType = "email_dir"         // opt-in Verzeichnis: email → FundusID (signiert)
	RecordRating         RecordType = "rating"            // Bewertung eines Handelspartners (an Escrow gebunden, signiert)
	RecordDriver         RecordType = "driver"            // Fahrerprofil im Transportdienst Drive (R635)
	RecordRide           RecordType = "ride"              // Fahrtgesuch im Transportdienst Drive (R635)
	RecordGroupBuy       RecordType = "groupbuy"          // Sammelbestellung (R696)
	RecordHistSync       RecordType = "hist_sync"         // Verlaufsabgleich zwischen den eigenen Nodes (verschlüsselt)
	RecordPurchase       RecordType = "purchase"          // Kaufvermerk je Escrow (Menge, Übergabe, Versandkosten)
	RecordBackupPtr      RecordType = "backup_ptr"        // Verweis auf die neueste verschlüsselte Sicherung (Kennung aus dem Passwort)
	RecordMailbox        RecordType = "mailbox"           // Offline-Nachrichten für eine FundusID (verschlüsselt, bis Abholung)
	RecordKeyDir         RecordType = "key_dir"           // FundusID → X25519-PubKey (für Verschlüsselung an beliebige Adressen)
	RecordOutbox         RecordType = "outbox"            // ausgehende Nachrichten die auf den Empfänger-PubKey warten
	RecordWalletLink     RecordType = "wallet_link"       // hinterlegte Wallet je Login (verschlüsselt, NUR lokal)
	RecordDisplayName    RecordType = "display_name"      // signierter Anzeigename je Fundus-ID (lokal, Verteilung per Präsenz)
	RecordPost           RecordType = "post"              // Feed-Beitrag (R812), öffentlich oder für Kontakte verschlüsselt
	RecordPostReact      RecordType = "post_react"        // Like, Kommentar oder Löschmarke zu einem Feed-Beitrag (R812)
	RecordFeedGroups     RecordType = "feed_groups"       // eigene Feed-Gruppen je Konto, selbst-verschlüsselt (R813)
	RecordNavPrefs       RecordType = "nav_prefs"         // Navigation je Konto (Zugriffsleiste, Menü, Kacheln), selbst-verschlüsselt (R928)
	RecordPartnerKeys    RecordType = "partner_keys"      // Partner-Freigaben je Konto (Schlüsselbund), selbst-verschlüsselt (R939)
	RecordFeedMedia      RecordType = "feed_media"        // NUR LOKAL: welche Feed-Beiträge eine Datei nutzen (R817)
	RecordTxIndex        RecordType = "txindex"           // NUR LOKAL: Buchungen je Adresse, Kennung "<adresse>/<höhe>-<tx>-<n>" (R823)
	RecordTxIndexStand   RecordType = "txindex_stand"     // NUR LOKAL: bis zu welchem Block der Buchungsindex reicht (R823)
	RecordMarktAngebot   RecordType = "markt_angebot"     // Nachbarschaftshandel: Teilnahme, Preisgrenzen, Position je Zähler (R832)
	RecordMarktViertel   RecordType = "markt_viertel"     // Nachbarschaftshandel: Viertelstundenwerte der Teilnehmer, gerätesigniert (R832)
	RecordMarktZuteilung RecordType = "markt_zuteilung"   // Nachbarschaftshandel: Zuteilung eines Erzeugers je Viertelstunde (R832)
	RecordMarktZahlung   RecordType = "markt_zahlung"     // NUR LOKAL: angenommene und bezahlte Zuteilungen (R832)
	RecordMarktAnnahme   RecordType = "markt_annahme"     // Nachbarschaftshandel: was ein Verbraucher je Viertelstunde angenommen hat (R844)
	RecordAeroEmpfaenger RecordType = "aero_empfaenger"   // Aeronautik: Node mit ADS-B-Empfänger und Standort (R845)
	RecordSpielRekord    RecordType = "spiel_rekord"      // Bestzeiten der Spiele, mit Replay als Beweis (R956)
	RecordNewsletterAbo  RecordType = "newsletter_abo"    // Newsletter-Adressbuch: Adresse je Konto, nur für den Herausgeber lesbar (R953)
	RecordHotspotPass    RecordType = "hotspot_pass"      // WLAN-Hotspot: Zugang im Verbund, HMAC-unterschrieben (R866)
	RecordMarktUeberweisung RecordType = "markt_ueberweisung" // NUR LOKAL: gebündelte Zahlung, fertig unterschrieben gespeichert (R844)
	RecordZaehlerBeleg   RecordType = "zaehler_beleg"     // ÖFFENTLICH: signierte Ablesungen einer zertifizierten Periode (R827)
	RecordZaehlerStand   RecordType = "zaehler_stand"     // NUR LOKAL: signierte Ablesung, die Endpunkt einer Periode wurde (R827)
	RecordAblesung       RecordType = "ablesung"          // NUR LOKAL: erste Ablesung jeder Minute, Kennung "<zähler>/<minute>" (R828)
	RecordViertelstunde  RecordType = "viertelstunde"     // NUR LOKAL: Bezug und Einspeisung je 15 min, Kennung "<zähler>/<beginn>" (R829)
	RecordViertelTag     RecordType = "viertel_tag"       // NUR LOKAL: Tagesbündel im verteilten Speicher, Kennung "<zähler>/<datum>" (R829)
)

// Record ist der generische Datencontainer im Fundus-Netz.
type Record struct {
	ID        string         `json:"id"`
	Type      RecordType     `json:"type"`
	OwnerID   string         `json:"owner_id"`            // Peer-ID des Erstellers
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt *time.Time     `json:"deleted_at,omitempty"` // Tombstone: gesetzt = gelöscht
	Data      map[string]any `json:"data"`                // typ-spezifische Nutzlast
	Signature []byte         `json:"signature"`           // krypto. Signatur des Owners
}

// SigningBytes erzeugt die kanonische Byte-Repraesentation eines Records die
// signiert/verifiziert wird. Die Signatur selbst ist NICHT enthalten (sonst
// zirkulaer). Aenderungen an ID, Type, OwnerID, Daten oder Loesch-Status
// invalidieren die Signatur. Stabil sortiert fuer deterministische Bytes.
func (r *Record) SigningBytes() []byte {
	payload := map[string]any{
		"id":       r.ID,
		"type":     string(r.Type),
		"owner_id": r.OwnerID,
		"data":     r.Data,
	}
	if r.DeletedAt != nil {
		payload["deleted"] = r.DeletedAt.UTC().Format(time.RFC3339Nano)
	}
	// json.Marshal sortiert map-Keys deterministisch → stabile Bytes
	b, _ := json.Marshal(payload)
	return b
}

// EnergyToken enthält die Messdaten eines Smart Meters.
// Wird als Record.Data eingebettet.
type EnergyToken struct {
	Timestamp time.Time `json:"timestamp"`
	MeterID   string    `json:"meter_id"`
	Lat       float64   `json:"lat"`
	Lon       float64   `json:"lon"`
	KWh       float64   `json:"kwh"`
	// Netzgebühr: wird beim Settlement berechnet aus Distanz zwischen
	// Erzeuger-Koordinaten und Verbraucher-Koordinaten
	GeneratorLat float64 `json:"generator_lat"`
	GeneratorLon float64 `json:"generator_lon"`
}

// Marshal serialisiert den Record als JSON.
func (r *Record) Marshal() ([]byte, error) {
	return json.Marshal(r)
}

// Store verwaltet lokale Daten und Peer-Replikate.
type Store struct {
	db   datastore.Batching
	log  *zap.Logger

	mu                 sync.RWMutex
	replicationTargets []string // Peer-IDs für die wir Daten cachen
	peerData           map[string][]string // peerID → Record-IDs

	// Kurzlebiger Cache für Stats() — entlastet die häufigen /v1/status-Calls
	// beim Seiten-Rendern (sonst 4× DB-Scan pro Seitenaufruf).
	statsCache   map[string]any
	statsCacheAt time.Time
	statsCacheMu sync.Mutex

	// verifySig prueft ob eine Record-Signatur zum OwnerID-Peer passt.
	// Wird vom P2P-Node gesetzt (SetSignatureVerifier). Nil = keine Pruefung
	// (z.B. in Tests). signierte Records von Peers werden nur akzeptiert
	// wenn die Signatur gueltig ist.
	verifySig func(ownerID string, data, signature []byte) bool

	// R955: Prüfer je Record-Typ. Verzeichniseinträge (Schlüssel, E-Mail,
	// Newsletter) tragen ihre Unterschrift in den Daten – ohne Prüfung konnte
	// jeder Peer fremde Einträge überschreiben (falscher Schlüssel, falsche
	// Wallet). Der Prüfer sieht den neuen und den vorhandenen Record und darf
	// den neuen bereinigen; false = verwerfen. Gilt für JEDEN Schreibweg.
	validators map[RecordType]func(neu, alt *Record) bool
}

// ErrAbgelehnt: Der Prüfer des Record-Typs hat den Eintrag verworfen.
var ErrAbgelehnt = errors.New("store: Eintrag vom Prüfer abgelehnt")

// SetValidator registriert den Prüfer eines Record-Typs (R955).
func (s *Store) SetValidator(t RecordType, fn func(neu, alt *Record) bool) {
	s.mu.Lock()
	if s.validators == nil {
		s.validators = map[RecordType]func(neu, alt *Record) bool{}
	}
	s.validators[t] = fn
	s.mu.Unlock()
}

func (s *Store) validator(t RecordType) func(neu, alt *Record) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.validators[t]
}

// SetSignatureVerifier registriert die Funktion zur Signaturpruefung
// eingehender Records (vom P2P-Node bereitgestellt).
func (s *Store) SetSignatureVerifier(fn func(ownerID string, data, signature []byte) bool) {
	s.mu.Lock()
	s.verifySig = fn
	s.mu.Unlock()
}

// checkSignature verifiziert einen eingehenden Record. Gibt true zurueck wenn
// die Signatur gueltig ist ODER (uebergangsweise) wenn kein Verifier gesetzt
// ist bzw. der Record (noch) keine Signatur traegt. So bleiben Altbestaende
// und Test-Setups funktionsfaehig, waehrend signierte Records geschuetzt sind.
func (s *Store) checkSignature(r *Record) bool {
	s.mu.RLock()
	vf := s.verifySig
	s.mu.RUnlock()
	if vf == nil {
		return true // kein Verifier (Test/Uebergang)
	}
	if len(r.Signature) == 0 {
		return true // unsigniert (Altbestand/Uebergang) - durch Owner-Check abgesichert
	}
	return vf(r.OwnerID, r.SigningBytes(), r.Signature)
}

// New öffnet oder erstellt die LevelDB-Datenbank.
func New(dataDir string, log *zap.Logger) (*Store, error) {
	dbPath := filepath.Join(dataDir, "db")
	db, err := leveldb.NewDatastore(dbPath, nil)
	if err != nil {
		return nil, fmt.Errorf("open leveldb at %s: %w", dbPath, err)
	}

	st := &Store{
		db:       db,
		log:      log,
		peerData: make(map[string][]string),
	}
	// R984: Die Indizes werden bei jedem Schreiben mitgepflegt (updateIndex,
	// updateInvIndex). Bis R983 wurden sie trotzdem bei JEDEM Start gelöscht
	// und Eintrag für Eintrag neu geschrieben – auf einem Pi über zwei Minuten,
	// in denen der Node keine Anfragen annahm. Jetzt nur noch, wenn der Index
	// fehlt, sein Aufbau sich geändert hat oder FUNDUS_INDEX_NEU=1 gesetzt ist.
	erzwingen := os.Getenv("FUNDUS_INDEX_NEU") == "1"
	for rt, felder := range indexedFields {
		soll := indexStandSoll(felder)
		if !erzwingen && st.indexStand("idx", rt) == soll {
			continue
		}
		if err := st.RebuildIndex(rt); err != nil {
			log.Warn("Index-Aufbau fehlgeschlagen", zap.String("type", string(rt)), zap.Error(err))
			continue
		}
		st.indexStandSetzen("idx", rt, soll)
	}
	// Invertierter Volltext-Index (Trigramme + Kategorie).
	for rt, felder := range invTextFields {
		soll := indexStandSoll(felder)
		if !erzwingen && st.indexStand("inv", rt) == soll {
			continue
		}
		beginn := time.Now()
		if err := st.RebuildInvIndex(rt); err != nil {
			log.Warn("Volltext-Index-Aufbau fehlgeschlagen", zap.String("type", string(rt)), zap.Error(err))
			continue
		}
		st.indexStandSetzen("inv", rt, soll)
		log.Info("Volltext-Index neu aufgebaut", zap.String("type", string(rt)), zap.Duration("dauer", time.Since(beginn)))
	}
	return st, nil
}

// Put speichert einen Record (eigener oder Replikat).
func (s *Store) Put(r *Record) error {
	if r.ID == "" {
		return fmt.Errorf("record has no ID")
	}
	// Alten Record für Prüfer und Index-Pflege laden.
	prev, _ := s.Get(r.Type, r.ID)
	if v := s.validator(r.Type); v != nil && r.DeletedAt == nil && !v(r, prev) {
		return ErrAbgelehnt
	}
	r.UpdatedAt = time.Now()

	raw, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("marshal record: %w", err)
	}

	key := datastoreKey(r.Type, r.ID)
	if err := s.db.Put(context.Background(), key, raw); err != nil {
		return err
	}
	s.updateIndex(r, prev)
	s.updateInvIndex(r, prev)
	return nil
}

// Get liest einen einzelnen Record.
func (s *Store) Get(recordType RecordType, id string) (*Record, error) {
	key := datastoreKey(recordType, id)
	raw, err := s.db.Get(context.Background(), key)
	if err == datastore.ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var r Record
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("unmarshal record: %w", err)
	}
	return &r, nil
}

// ListPrefix gibt nur die Records eines Typs zurück, deren ID mit idPrefix
// beginnt (R613). Postfach- und Verlaufseinträge liegen seit R583 netzweit auf
// JEDEM Node; sie alle einzulesen kostete auf einem Pi viel Arbeitsspeicher –
// zusammen mit einer Anmeldung (256 MB Schlüsselableitung) reichte das, um den
// Dienst über seine Speichergrenze zu treiben.
// ListUnterPfad liest alle Datensätze, deren Kennung mit "<segment>/" beginnt
// (R823) – als ECHTE Pfadabfrage der Datenbank, ohne den ganzen Typ zu lesen.
// go-ds-leveldb legt Präfixe als Pfad aus; hier ist genau das gewollt. Für
// große lokale Bestände wie den Buchungsindex, dessen Kennungen die Adresse
// als Pfadsegment tragen.
// TypSchrittweiseLeeren löscht bis zu max Datensätze eines Typs und meldet,
// wie viele es waren (R828). Liest nur Schlüssel, nie die Inhalte – auch
// Millionen Einträge passen so nicht auf einmal in den Arbeitsspeicher. Nur
// für Typen ohne Zusatzindex.
func (s *Store) TypSchrittweiseLeeren(recordType RecordType, max int) (int, error) {
	if _, indiziert := indexedFields[recordType]; indiziert {
		return 0, fmt.Errorf("Typ %s hat einen Zusatzindex – nicht schrittweise löschbar", recordType)
	}
	results, err := s.db.Query(context.Background(), query.Query{Prefix: "/" + string(recordType), KeysOnly: true})
	if err != nil {
		return 0, err
	}
	var schluessel []string
	for result := range results.Next() {
		if result.Error != nil {
			continue
		}
		schluessel = append(schluessel, result.Key)
		if len(schluessel) >= max {
			break
		}
	}
	results.Close()
	ctx := context.Background()
	n := 0
	for _, k := range schluessel {
		if s.db.Delete(ctx, datastore.NewKey(k)) == nil {
			n++
		}
	}
	return n, nil
}

func (s *Store) ListUnterPfad(recordType RecordType, segment string) ([]*Record, error) {
	results, err := s.db.Query(context.Background(), query.Query{Prefix: "/" + string(recordType) + "/" + segment})
	if err != nil {
		return nil, err
	}
	defer results.Close()
	var out []*Record
	for result := range results.Next() {
		if result.Error != nil {
			continue
		}
		var r Record
		if json.Unmarshal(result.Value, &r) == nil {
			out = append(out, &r)
		}
	}
	return out, nil
}

func (s *Store) ListPrefix(recordType RecordType, idPrefix string) ([]*Record, error) {
	// R813: Das Präfix NICHT an die Datenbank weiterreichen.
	//
	// go-ds-leveldb legt ein Abfragepräfix als PFAD aus und hängt einen
	// Schrägstrich an: "/mailbox/mailbox:0xab:" suchte nach
	// "/mailbox/mailbox:0xab:/…". Keine Kennung enthält dort einen
	// Schrägstrich – die Suche fand deshalb NIE etwas. Betroffen waren das
	// Messenger-Postfach (Abholung), der Verlaufsabgleich und die Reaktionen
	// im Feed (Likes, Kommentare, Löschmarken).
	//
	// Abgefragt wird jetzt der Datensatztyp – das ist ein echter Pfad – und das
	// Kennungspräfix hier verglichen.
	typPfad := "/" + string(recordType)
	results, err := s.db.Query(context.Background(), query.Query{Prefix: typPfad})
	if err != nil {
		return nil, err
	}
	defer results.Close()
	var out []*Record
	for result := range results.Next() {
		if result.Error != nil {
			continue
		}
		if !strings.HasPrefix(strings.TrimPrefix(result.Key, typPfad+"/"), idPrefix) {
			continue
		}
		var r Record
		if err := json.Unmarshal(result.Value, &r); err != nil {
			continue
		}
		out = append(out, &r)
	}
	return out, nil
}

// List gibt alle Records eines Typs zurück.
func (s *Store) List(recordType RecordType) ([]*Record, error) {
	prefix := fmt.Sprintf("/%s/", string(recordType))
	results, err := s.db.Query(context.Background(), query.Query{
		Prefix: prefix,
	})
	if err != nil {
		return nil, err
	}
	defer results.Close()

	var records []*Record
	for result := range results.Next() {
		if result.Error != nil {
			return nil, result.Error
		}
		var r Record
		if err := json.Unmarshal(result.Value, &r); err != nil {
			s.log.Warn("Corrupt record skipped", zap.String("key", result.Key))
			continue
		}
		// Tombstones (gelöschte Records) nicht zurückgeben
		if r.DeletedAt != nil {
			continue
		}
		records = append(records, &r)
	}
	return records, nil
}

// listIncludingDeleted liefert alle Records eines Typs INKLUSIVE Tombstones
// (fuer Peer-Sync, damit Loeschungen mitpropagiert werden).
func (s *Store) listIncludingDeleted(recordType RecordType) ([]*Record, error) {
	prefix := fmt.Sprintf("/%s/", string(recordType))
	results, err := s.db.Query(context.Background(), query.Query{Prefix: prefix})
	if err != nil {
		return nil, err
	}
	defer results.Close()

	var records []*Record
	for result := range results.Next() {
		if result.Error != nil {
			return nil, result.Error
		}
		var r Record
		if err := json.Unmarshal(result.Value, &r); err != nil {
			continue
		}
		records = append(records, &r) // Tombstones bleiben drin
	}
	return records, nil
}

// Delete markiert einen Record als gelöscht (Tombstone).
// Der Tombstone bleibt im Storage damit Peers die Löschung übernehmen können.
func (s *Store) Delete(recordType RecordType, id string) error {
	existing, err := s.Get(recordType, id)
	if err != nil || existing == nil {
		// Bereits gelöscht oder nie vorhanden – kein Fehler
		return nil
	}
	now := time.Now().UTC()
	existing.DeletedAt = &now
	existing.UpdatedAt = now
	existing.Data      = nil // Nutzlast freigeben
	return s.Put(existing)
}

// HardDelete entfernt einen Record dauerhaft (nur für interne Bereinigung).
func (s *Store) HardDelete(recordType RecordType, id string) error {
	// R984: Indexeinträge mit entfernen – sie werden beim Start nicht mehr
	// neu aufgebaut, verwaiste Einträge blieben sonst für immer liegen.
	_, idx := indexedFields[recordType]
	_, inv := invTextFields[recordType]
	var prev *Record
	if idx || inv {
		prev, _ = s.Get(recordType, id)
	}
	if err := s.db.Delete(context.Background(), datastoreKey(recordType, id)); err != nil {
		return err
	}
	if prev != nil && prev.DeletedAt == nil {
		weg := *prev
		jetzt := time.Now().UTC()
		weg.DeletedAt = &jetzt
		s.updateIndex(&weg, prev)
		s.updateInvIndex(&weg, prev)
	}
	return nil
}

// --- Stand der Indizes (R984) ---

// indexStandVersion erhöhen, wenn sich die Art ändert, wie Indexeinträge
// gebildet werden (Schlüsselform, Trigramme, Normalisierung) – dann bauen alle
// Nodes ihren Index beim nächsten Start einmal neu auf.
const indexStandVersion = "1"

func indexStandSoll(felder []string) string {
	return indexStandVersion + "|" + strings.Join(felder, ",")
}

func indexStandKey(art string, rt RecordType) datastore.Key {
	return datastore.NewKey("/" + art + "/_stand/" + string(rt))
}

func (s *Store) indexStand(art string, rt RecordType) string {
	raw, err := s.db.Get(context.Background(), indexStandKey(art, rt))
	if err != nil {
		return ""
	}
	return string(raw)
}

func (s *Store) indexStandSetzen(art string, rt RecordType, soll string) {
	_ = s.db.Put(context.Background(), indexStandKey(art, rt), []byte(soll))
}

// stapel schreibt viele Einträge gebündelt (R984) – einzelne Schreibvorgänge
// kosten auf einer SD-Karte ein Vielfaches.
type stapel struct {
	s *Store
	b datastore.Batch
	n int
}

func (s *Store) neuerStapel() *stapel { return &stapel{s: s} }

func (st *stapel) bereit() bool {
	if st.b == nil {
		b, err := st.s.db.Batch(context.Background())
		if err != nil {
			return false
		}
		st.b = b
	}
	return true
}

func (st *stapel) put(k datastore.Key, v []byte) {
	if !st.bereit() {
		_ = st.s.db.Put(context.Background(), k, v)
		return
	}
	_ = st.b.Put(context.Background(), k, v)
	st.gezaehlt()
}

func (st *stapel) del(k datastore.Key) {
	if !st.bereit() {
		_ = st.s.db.Delete(context.Background(), k)
		return
	}
	_ = st.b.Delete(context.Background(), k)
	st.gezaehlt()
}

func (st *stapel) gezaehlt() {
	st.n++
	if st.n >= 2000 {
		_ = st.ende()
	}
}

func (st *stapel) ende() error {
	if st.b == nil {
		return nil
	}
	err := st.b.Commit(context.Background())
	st.b, st.n = nil, 0
	return err
}

// HandleIncoming verarbeitet eine per P2P empfangene Nachricht.
func (s *Store) HandleIncoming(topic string, fromPeerID string, data []byte) error {
	s.mu.RLock()
	isTarget := false
	for _, id := range s.replicationTargets {
		if id == fromPeerID {
			isTarget = true
			break
		}
	}
	s.mu.RUnlock()

	// Partner-Ads werden immer gecacht (kein Replikations-Target nötig)
	isPartnerTopic := topic == "fundus.partner" || topic == "fundus.partner.search"

	// Oeffentliche Marktplatz-Topics (Listings, Zertifikate, Jobs, Energie)
	// werden von ALLEN Peers live gecacht - nicht nur von Replikations-Targets.
	// Sonst saehe ein Node nur Angebote seiner ~5 Targets statt des ganzen
	// Marktes. Zusammen mit dem Peer-Sync (Bestandsabgleich beim Connect)
	// ergibt das einen konsistenten, vollstaendigen Marktplatz.
	isPublicMarket := topic == "fundus.listings" || topic == "fundus.certificate" ||
		topic == "fundus.drive" || // Drive: Fahrerprofile und Gesuche (R635)
		topic == "fundus.feed" || // Feed: Beiträge und Reaktionen (R812)
		topic == "fundus.jobs" || topic == "fundus.energy"

	// Persönliche, verschlüsselte Records (Mailbox, Kontakte, Email-Verzeichnis)
	// werden netzweit gecacht, damit sie an jedem Node abrufbar sind, an dem
	// sich der Nutzer einloggt. Inhalt ist Ende-zu-Ende- bzw. Self-verschlüsselt
	// (bzw. signiert beim Verzeichnis), daher unkritisch zu verteilen.
	// R585: fundus.histsync gehört ebenfalls hierher – der Verlaufsabgleich
	// wurde sonst von jedem anderen Node stillschweigend verworfen und kam
	// nie auf dem zweiten eigenen Node an.
	isPersonal := topic == "fundus.mailbox" || topic == "fundus.contacts" ||
		topic == "fundus.emaildir" || topic == "fundus.keydir" || topic == "fundus.histsync" ||
		topic == "fundus.newsletter" || // R953: versiegelt, Unterschrift prüft der Herausgeber
		topic == "fundus.spiele" // R956: Bestzeiten, der Prüfer fährt das Replay nach
	if isPersonal {
		var r Record
		if err := json.Unmarshal(data, &r); err != nil {
			return err
		}
		if r.ID == "" || r.Type == "" {
			return nil
		}
		if s.log != nil {
			s.log.Info("Personal-Record via P2P empfangen", zap.String("topic", topic), zap.String("id", r.ID))
		}
		return s.PutSynced(&r)
	}

	if !isTarget && !isPartnerTopic && !isPublicMarket {
		return nil
	}

	// Partner-Ads in eigene RecordTypes speichern (nicht als generischer Record).
	// Schlüssel ist der URHEBER der Ad (FundusID, sonst dessen Peer-ID) – NICHT
	// fromPeerID: das ist nur der weiterleitende Peer. Über einen einzelnen
	// Zwischen-Node (z.B. entfernter Node hinter NAT) kamen sonst alle Ads unter
	// derselben ID an und überschrieben sich gegenseitig.
	if topic == "fundus.partner" {
		key, owner := PartnerAdKey(data, fromPeerID)
		rec := &Record{
			ID:        "peer-ad-" + key,
			Type:      RecordPartnerAd,
			OwnerID:   owner,
			CreatedAt: time.Now(),
			Data:      map[string]any{"raw": string(data)},
		}
		return s.Put(rec)
	}
	if topic == "fundus.partner.search" {
		key, owner := PartnerAdKey(data, fromPeerID)
		rec := &Record{
			ID:        "peer-search-ad-" + key,
			Type:      RecordPartnerSearchAd,
			OwnerID:   owner,
			CreatedAt: time.Now(),
			Data:      map[string]any{"raw": string(data)},
		}
		return s.Put(rec)
	}

	// Generische Records für Replikations-Targets
	var r Record
	if err := json.Unmarshal(data, &r); err != nil {
		return fmt.Errorf("unmarshal incoming: %w", err)
	}

	// R828: Sekundenwerte älterer Nodes nicht mehr annehmen. Ablesungen
	// bleiben auf dem eigenen Node; ins Netz gehen nur Belege.
	if r.Type == RecordEnergy {
		return nil
	}

	if !netzTypen[r.Type] { // R989
		s.log.Warn("Eingehender Record eines rein lokalen Typs verworfen",
			zap.String("peer", fromPeerID), zap.String("type", string(r.Type)))
		return nil
	}

	// SICHERHEIT: Signatur pruefen. Ein signierter Record mit UNGUELTIGER
	// Signatur wird sofort verworfen (Manipulationsversuch).
	if !s.checkSignature(&r) {
		s.log.Warn("Eingehender Record mit ungueltiger Signatur verworfen",
			zap.String("peer", fromPeerID), zap.String("id", r.ID))
		return nil
	}

	// SICHERHEIT: Ein eingehender Record darf einen bestehenden nur dann
	// ueberschreiben/loeschen, wenn die OwnerID uebereinstimmt. Sonst koennte
	// ein boeswilliger Peer fremde Angebote manipulieren oder loeschen, indem
	// er Records mit fremder ID aber eigenem/gefaelschtem Inhalt sendet.
	// (Vollstaendiger Schutz folgt mit krypto. Signaturen ueber Record.Signature.)
	if existing, gerr := s.Get(r.Type, r.ID); gerr == nil && existing != nil {
		// Adoption: ein unsignierter Altbestand darf von einem signierten
		// Record (z.B. adoptiertem Tombstone) ueberschrieben werden.
		legacyExisting := len(existing.Signature) == 0
		if existing.OwnerID != "" && existing.OwnerID != r.OwnerID && !legacyExisting {
			s.log.Warn("Eingehender Record mit abweichender OwnerID verworfen",
				zap.String("peer", fromPeerID),
				zap.String("id", r.ID),
				zap.String("existing_owner", existing.OwnerID),
				zap.String("incoming_owner", r.OwnerID),
			)
			return nil
		}
		// LOESCH-SCHUTZ: lokaler Tombstone wird nicht durch aelteren
		// nicht-geloeschten Record wiederbelebt.
		if existing.DeletedAt != nil && r.DeletedAt == nil &&
			!r.UpdatedAt.After(existing.UpdatedAt) {
			return nil
		}
	}

	// Tombstone empfangen → lokal als Tombstone SPEICHERN (nicht hart loeschen).
	// Hart loeschen wuerde den Re-Sync wieder zulassen; ein gespeicherter
	// Tombstone blockt die Wiederbelebung dauerhaft.
	if r.DeletedAt != nil {
		_ = s.Put(&r)
		s.log.Debug("Tombstone applied from peer",
			zap.String("peer", fromPeerID),
			zap.String("id", r.ID),
		)
		return nil
	}

	if err := s.Put(&r); err != nil {
		return err
	}

	s.mu.Lock()
	s.peerData[fromPeerID] = append(s.peerData[fromPeerID], r.ID)
	s.mu.Unlock()

	s.log.Debug("Replicated record from peer",
		zap.String("peer", fromPeerID),
		zap.String("id", r.ID),
		zap.String("type", string(r.Type)),
	)
	return nil
}

// UpdateReplicationTargets wählt aus der Peer-Liste bis zu maxPeers Targets aus.
// Bevorzugt Peers mit denen wir bereits Daten geteilt haben.
func (s *Store) UpdateReplicationTargets(peers []peer.ID, maxPeers int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if maxPeers > len(peers) {
		maxPeers = len(peers)
	}

	targets := make([]string, 0, maxPeers)
	for i, p := range peers {
		if i >= maxPeers {
			break
		}
		targets = append(targets, p.String())
	}

	s.replicationTargets = targets
	s.log.Info("Replication targets updated",
		zap.Int("count", len(targets)),
		zap.Strings("peers", targets),
	)
	return nil
}

// Stats gibt eine Übersicht über den Speicherstand zurück.
// PublicRecordTypes sind die Record-Typen die zwischen Peers synchronisiert
// werden (oeffentlicher Marktplatz-Bestand). Partner-Profile/Salt bleiben privat.
var PublicRecordTypes = []RecordType{
	RecordListing,
	RecordCertificate,
	// RecordEnergy NICHT mehr (R828): Sekundenwerte blieben sonst auf jedem
	// Node liegen – rund 35 MB je Zähler und Tag. Ablesungen bleiben lokal.
	RecordZaehlerBeleg, // R827: Belege zu Zähler-Zertifikaten, für jeden prüfbar
	// Nachbarschaftshandel (R832): nur wer teilnimmt, veröffentlicht seine
	// Viertelstundenwerte – gerätesigniert, also für jeden prüfbar.
	RecordMarktAngebot,
	RecordMarktViertel,
	RecordMarktZuteilung,
	RecordMarktAnnahme, // R844: für den Abgleich beim Erzeuger
	RecordAeroEmpfaenger, // R845: Nodes ohne Stick finden den nächsten Empfänger
	RecordHotspotPass, // R866: Zugänge auf allen Knoten eines Verbunds
	RecordNewsletterAbo, // R953: versiegelte Newsletter-Adressen, auf allen Nodes
	RecordSpielRekord, // R956: Bestzeiten – jeder Node prüft das Replay selbst
	RecordJob,
	// Kaufvermerke (R572): Der Kauf läuft auf dem Node des Käufers. Nur wenn
	// dieser Vermerk im Netz landet, kennt auch der Verkäufer den Bestand.
	// Er enthält keine Adresse – die geht verschlüsselt per Messenger.
	RecordPurchase,
	// Drive (R635): Fahrerprofile und Fahrtgesuche sind öffentlich – jeder soll
	// Gesuche sehen und Fahrer auf der Karte finden können.
	RecordDriver,
	RecordRide,
	// Sammelbestellungen (R696): öffentlich, damit Nachbarn sie überhaupt
	// finden und mitbestellen können.
	RecordGroupBuy,
	// Feed (R812): Beiträge und Reaktionen. Echtheit über die Signatur des
	// Autors, nicht nur des Nodes; Kontakt-Beiträge sind verschlüsselt.
	RecordPost,
	RecordPostReact,
	// Verlaufsabgleich (R584): verschlüsselte Verlaufseinträge, damit derselbe
	// Nutzer von mehreren eigenen Nodes aus denselben Verlauf sieht. Lesbar
	// nur mit dem Schlüssel der angemeldeten Identität.
	RecordHistSync,
	// Navigation je Konto (R928): selbst-verschlüsselt, folgt dem Konto auf
	// jeden Node, auch auf einen, der beim Speichern nicht zuhörte.
	RecordNavPrefs,
	RecordPartnerKeys, // R939: selbst-verschlüsselt, nur der Besitzer kann ihn lesen
	// Postfach (R583): Bisher wurden diese Einträge nur im Moment des Sendens
	// gerufen – ein Node, der gerade nicht zuhörte, bekam die Nachricht nie.
	// Beim Abgleich werden sie jetzt nachgeholt. Der Inhalt ist
	// Ende-zu-Ende verschlüsselt; lesbar nur für den Empfänger.
	RecordMailbox,
	// Partner-Ads NICHT hier: sie liefen mit ihrer Original-ID ("my-search-ad")
	// ein und überschrieben das eigene Such-Profil. Sie haben ein eigenes
	// Pull-Protokoll (api/partner.go, PartnerPullProtocol).
}

// ListAllPublic liefert alle oeffentlichen Records (fuer Peer-Sync).
// Inklusive Tombstones, damit Loeschungen mitsynchronisiert werden.
func (s *Store) ListAllPublic() ([]*Record, error) {
	var all []*Record
	for _, rt := range PublicRecordTypes {
		recs, err := s.listIncludingDeleted(rt)
		if err != nil {
			continue // ein Typ-Fehler darf den Sync nicht abbrechen
		}
		all = append(all, recs...)
	}
	return all, nil
}

// netzTypen: Datensatztypen, die von anderen Nodes angenommen werden (R989) –
// der öffentliche Bestand und die persönlichen, verschlüsselten Einträge mit
// eigenem Verteilweg. Alles andere (hinterlegte Wallet, Adressbuch,
// Partnerprofil, Zahlungen, Buchungsindex …) ist NUR LOKAL. Vorher wurde jeder
// Typ angenommen: Ein Peer konnte lokale Einträge überschreiben oder löschen.
var netzTypen = func() map[RecordType]bool {
	m := map[RecordType]bool{
		RecordContacts: true, RecordEmailDir: true, RecordKeyDir: true,
		RecordRating: true, RecordBackupPtr: true, RecordFeedGroups: true,
	}
	for _, t := range PublicRecordTypes {
		m[t] = true
	}
	return m
}()

// AusNetzErlaubt meldet, ob ein Datensatztyp von anderen Nodes kommen darf.
func AusNetzErlaubt(t RecordType) bool { return netzTypen[t] }

// PutSynced speichert einen per Peer-Sync empfangenen Record. Anders als
// HandleIncoming ist KEIN Replication-Target noetig - der Sync ist explizit
// angefragt. Es gilt last-write-wins: ein vorhandener neuerer Record wird
// nicht ueberschrieben. Tombstones (DeletedAt) werden respektiert.
func (s *Store) PutSynced(r *Record) (err error) {
	if r == nil || r.ID == "" || r.Type == "" {
		return fmt.Errorf("store: ungueltiger sync-record")
	}
	if !netzTypen[r.Type] {
		return fmt.Errorf("store: Typ %q wird nicht aus dem Netz angenommen", string(r.Type))
	}
	// Signatur pruefen (ungueltig signierte Records verwerfen)
	if !s.checkSignature(r) {
		return nil
	}
	// R955: Typen mit eigenem Prüfer – Löschmarken aus dem Netz gelten nicht
	// (sonst könnte jeder Peer fremde Verzeichniseinträge löschen).
	if s.validator(r.Type) != nil {
		if r.DeletedAt != nil {
			return nil
		}
		defer func() {
			if errors.Is(err, ErrAbgelehnt) {
				err = nil
			}
		}()
	}
	existing, err := s.Get(r.Type, r.ID)
	if err == nil && existing != nil {
		// Geraeteliste im Schluesselverzeichnis ZUSAMMENFUEHREN (R592):
		// Mehrere Nodes desselben Nutzers schreiben diesen Eintrag. Mit
		// "neueste Fassung gewinnt" loeschte jeder Node die Geraete der
		// anderen wieder heraus – Nachrichten gingen dann nur an eines.
		if r.Type == RecordKeyDir {
			mergeKeyDirPeers(r.Data, existing.Data)
			if !r.UpdatedAt.After(existing.UpdatedAt) {
				// Eingehender ist aelter: lokalen Eintrag behalten, aber um
				// die dort fehlenden Geraete ergaenzen.
				if mergeKeyDirPeers(existing.Data, r.Data) {
					existing.UpdatedAt = time.Now()
					return s.Put(existing)
				}
				return nil
			}
		}
		// SICHERHEIT: abweichende OwnerID -> nicht ueberschreiben.
		// Ausnahme: existing ist ein UNSIGNIERTER Altbestand (Adoption erlaubt).
		ownerMismatch := existing.OwnerID != "" && existing.OwnerID != r.OwnerID
		legacyExisting := len(existing.Signature) == 0
		if ownerMismatch && !legacyExisting {
			return nil
		}
		// LOESCH-SCHUTZ: Ist der lokale Record bereits ein Tombstone, darf ein
		// eingehender NICHT-geloeschter Record ihn nicht "wiederbeleben",
		// solange der Tombstone nicht aelter ist. Verhindert dass geloeschte
		// Angebote durch Re-Sync vom Peer zurueckkommen.
		if existing.DeletedAt != nil && r.DeletedAt == nil {
			if !r.UpdatedAt.After(existing.UpdatedAt) {
				return nil
			}
		}
		// Vorhanden: nur uebernehmen wenn der eingehende neuer ist
		if !r.UpdatedAt.After(existing.UpdatedAt) {
			return nil
		}
	}
	return s.Put(r)
}

func (s *Store) Stats() map[string]any {
	// Kurzlebiger Cache (2s): bei häufigen Render-Calls nicht jedes Mal die DB
	// 4× scannen. Verhindert, dass Seiten bei Backend-Last hängen.
	s.statsCacheMu.Lock()
	if s.statsCache != nil && time.Since(s.statsCacheAt) < 2*time.Second {
		cached := s.statsCache
		s.statsCacheMu.Unlock()
		return cached
	}
	s.statsCacheMu.Unlock()

	s.mu.RLock()
	counts := map[string]int{}
	for _, rt := range []RecordType{RecordListing, RecordCertificate, RecordEnergy, RecordJob} {
		records, _ := s.List(rt)
		counts[string(rt)] = len(records)
	}
	result := map[string]any{
		"records":              counts,
		"replication_targets":  len(s.replicationTargets),
		"peer_data_cached_for": len(s.peerData),
	}
	s.mu.RUnlock()

	s.statsCacheMu.Lock()
	s.statsCache = result
	s.statsCacheAt = time.Now()
	s.statsCacheMu.Unlock()
	return result
}

// Close schließt die Datenbank.
func (s *Store) Close() error {
	return s.db.Close()
}

// =============================================================================
//  Hilfsfunktionen
// =============================================================================

func datastoreKey(rt RecordType, id string) datastore.Key {
	return datastore.NewKey(fmt.Sprintf("/%s/%s", string(rt), id))
}

// PartnerAdKey liefert den Speicher-Schlüssel und Eigentümer einer Partner-Ad
// anhand ihres Inhalts: FundusID des Urhebers, sonst dessen Peer-ID, sonst der
// übergebene Fallback (weiterleitender Peer).
func PartnerAdKey(raw []byte, fallback string) (key, owner string) {
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	fid, _ := m["fundus_id"].(string)
	pid, _ := m["peer_id"].(string)
	owner = pid
	if owner == "" {
		owner = fallback
	}
	switch {
	case fid != "":
		key = strings.ToLower(fid)
	case pid != "":
		key = pid
	default:
		key = fallback
	}
	return key, owner
}

// mergeKeyDirPeers ergaenzt die Geraeteliste in dst um die Eintraege aus src.
// Rueckgabe: true, wenn dst dadurch veraendert wurde. Bei gleichem Geraet
// gewinnt der neuere Zeitstempel.
func mergeKeyDirPeers(dst, src map[string]any) bool {
	if dst == nil || src == nil {
		return false
	}
	type entry struct {
		m  map[string]any
		ts float64
	}
	byID := map[string]entry{}
	collect := func(d map[string]any) {
		arr, _ := d["peers"].([]any)
		for _, v := range arr {
			m, ok := v.(map[string]any)
			if !ok {
				continue
			}
			pid, _ := m["peer_id"].(string)
			if pid == "" {
				continue
			}
			ts := float64(0)
			switch t := m["ts"].(type) {
			case float64:
				ts = t
			case int64:
				ts = float64(t)
			case int:
				ts = float64(t)
			}
			if cur, ok := byID[pid]; !ok || ts > cur.ts {
				byID[pid] = entry{m: m, ts: ts}
			}
		}
		// Einzeleintrag aelterer Fassungen mit uebernehmen.
		if pid, ok := d["peer_id"].(string); ok && pid != "" {
			if _, exists := byID[pid]; !exists {
				byID[pid] = entry{m: map[string]any{"peer_id": pid, "ts": float64(time.Now().Unix())}}
			}
		}
	}
	before := 0
	if arr, ok := dst["peers"].([]any); ok {
		before = len(arr)
	}
	collect(dst)
	collect(src)
	out := make([]any, 0, len(byID))
	for _, e := range byID {
		out = append(out, e.m)
	}
	dst["peers"] = out
	return len(out) != before
}
