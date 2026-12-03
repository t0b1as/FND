package api

// Prüfung verteilter Einträge (R955).
//
// Schlüsselverzeichnis, E-Mail-Verzeichnis, Newsletter-Adressbuch und die
// selbst-verschlüsselten Einträge eines Kontos (Kontakte, Feed-Gruppen,
// Navigation, Partner-Schlüsselbund) laufen über Topics, auf denen jeder Peer
// schreiben kann. Bisher galt „neueste Fassung gewinnt“ ohne jede Prüfung:
//
//   - keydir: Ein Peer konnte zu einer fremden Fundus-ID einen eigenen
//     X25519-Schlüssel eintragen (Nachrichten gingen dann verschlüsselt an
//     ihn) oder die Wallet-Adresse austauschen (Zahlungen „an die Fundus-ID“
//     gingen an ihn).
//   - emaildir: fremde Zuordnung überschreiben.
//   - Kontakte usw.: mit Datenmüll überschreiben (Daten weg).
//
// Jetzt prüft der Speicher jeden Schreibweg mit diesen Prüfern.

import (
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/fundus/node/internal/chain"
	"github.com/fundus/node/internal/identity"
	"github.com/fundus/node/internal/storage"
	"go.uber.org/zap"
)

func recText(r *storage.Record, k string) string {
	if r == nil || r.Data == nil {
		return ""
	}
	v, _ := r.Data[k].(string)
	return v
}

func istHex(t string, n int) bool {
	b, err := hex.DecodeString(t)
	return err == nil && len(b) == n
}

// ── Schlüsselverzeichnis ─────────────────────────────────────────────────────

func keydirWalletText(fid, wallet string) []byte {
	return []byte("fundus-keydir-wallet|" + fid + "|" + wallet)
}

func keydirChainText(wallet, fid string) []byte { return []byte(wallet + "|" + fid) }

// keydirWalletBelegt: Hat die Fundus-ID die Wallet-Adresse selbst unterschrieben?
func keydirWalletBelegt(r *storage.Record, fid, wallet string) bool {
	return wallet != "" && wallet != fid && identity.Verify(keydirWalletText(fid, wallet), recText(r, "wsig"), fid, recText(r, "ed25519"))
}

// keydirPruefen: Eintrag unter der Fundus-ID braucht die Unterschrift des
// Kontos über den X25519-Schlüssel; eine Wallet-Adresse zählt nur mit eigener
// Unterschrift (sonst wird sie entfernt). Ein Eintrag unter der Wallet-Adresse
// braucht zusätzlich die Unterschrift des Wallet-Schlüssels.
func keydirPruefen(neu, alt *storage.Record) bool {
	if neu == nil || neu.Data == nil || !strings.HasPrefix(neu.ID, "keydir:") {
		return false
	}
	ziel := strings.TrimPrefix(neu.ID, "keydir:")
	fid, x := strings.ToLower(recText(neu, "fundus_id")), recText(neu, "x25519")
	if fid == "" || !istHex(strings.TrimPrefix(x, "0x"), 32) {
		return false
	}
	if !identity.Verify([]byte(fid+"|"+x), recText(neu, "sig"), fid, recText(neu, "ed25519")) {
		return false
	}
	if ziel == fid {
		w := strings.ToLower(recText(neu, "wallet_address"))
		if w != "" && !keydirWalletBelegt(neu, fid, w) {
			delete(neu.Data, "wallet_address")
			delete(neu.Data, "wsig")
			w = ""
		}
		// Eine belegte Wallet-Adresse geht nicht verloren, nur weil eine
		// Fassung ohne sie eintrifft (Altbestand oder gekürzte Kopie).
		if w == "" && alt != nil && alt.DeletedAt == nil && strings.ToLower(recText(alt, "fundus_id")) == fid {
			if aw := strings.ToLower(recText(alt, "wallet_address")); keydirWalletBelegt(alt, fid, aw) {
				neu.Data["wallet_address"], neu.Data["wsig"] = aw, recText(alt, "wsig")
			}
		}
		return true
	}
	// Eintrag unter der Wallet-Adresse
	if !keydirWalletBelegt(neu, fid, ziel) {
		return false
	}
	csig, err := hex.DecodeString(recText(neu, "csig"))
	if err != nil || len(csig) == 0 {
		return false
	}
	addr, err := chain.RecoverMessageSigner("keydir", keydirChainText(ziel, fid), csig)
	return err == nil && strings.EqualFold(addr.Hex(), ziel)
}

// keydirUnterschriften: wsig (Konto → Wallet) und csig (Wallet → Konto).
func keydirUnterschriften(id *identity.Identity, fid, wallet string) (wsig, csig string) {
	if id == nil || wallet == "" || wallet == fid {
		return "", ""
	}
	wsig, _ = id.Sign(keydirWalletText(fid, wallet))
	if k, err := id.ChainPrivateKey(); err == nil && k != nil {
		if b, err := chain.SignMessage("keydir", keydirChainText(wallet, fid), k); err == nil {
			csig = hex.EncodeToString(b)
		}
	}
	return wsig, csig
}

// keydirAusNetz: Antwort eines Peers / der DHT auf die Frage nach rid –
// nur genau dieser Eintrag, geprüft, wird abgelegt.
func (s *Server) keydirAusNetz(raw []byte, rid string) *storage.Record {
	var dr storage.Record
	if len(raw) == 0 || json.Unmarshal(raw, &dr) != nil {
		return nil
	}
	if dr.Type != storage.RecordKeyDir || dr.ID != "keydir:"+strings.ToLower(rid) || dr.DeletedAt != nil || !keydirPruefen(&dr, nil) {
		return nil
	}
	if s.store.Put(&dr) != nil {
		return nil
	}
	return &dr
}

// ── E-Mail-Verzeichnis ───────────────────────────────────────────────────────

// emaildirPruefen: vom Konto unterschrieben; eine belegte Adresse kann kein
// anderes Konto übernehmen (frei wird sie erst mit Ablauf des Eintrags).
func emaildirPruefen(neu, alt *storage.Record) bool {
	email, fid := recText(neu, "email"), strings.ToLower(recText(neu, "fundus_id"))
	if email == "" || fid == "" || email != strings.ToLower(strings.TrimSpace(email)) ||
		neu.ID != "emaildir:"+hex.EncodeToString(blake3EmailKey(email)) {
		return false
	}
	if !identity.Verify([]byte(email+"|"+fid), recText(neu, "sig"), fid, recText(neu, "pub_key")) {
		return false
	}
	if alt != nil && alt.DeletedAt == nil {
		if af := strings.ToLower(recText(alt, "fundus_id")); af != "" && af != fid &&
			identity.Verify([]byte(recText(alt, "email")+"|"+af), recText(alt, "sig"), af, recText(alt, "pub_key")) {
			return false
		}
	}
	return true
}

// ── Newsletter-Adressbuch ────────────────────────────────────────────────────

func nlAboPruefen(neu, alt *storage.Record) bool {
	fid, stand := strings.ToLower(recText(neu, "fundus_id")), recText(neu, "stand")
	n, err := strconv.ParseInt(stand, 10, 64)
	if fid == "" || neu.ID != "nlabo:"+fid || err != nil || n <= 0 || n > time.Now().Unix()+600 || len(recText(neu, "siegel")) > 4096 {
		return false
	}
	if !identity.Verify(nlSignaturText(fid, stand, recText(neu, "aktiv"), recText(neu, "siegel")), recText(neu, "sig"), fid, recText(neu, "pub_key")) {
		return false
	}
	if alt != nil && alt.DeletedAt == nil {
		if a, err := strconv.ParseInt(recText(alt, "stand"), 10, 64); err == nil && a > n {
			return false // ältere Fassung (etwa eine widerrufene Zustimmung) nicht zurückholen
		}
	}
	return true
}

// ── selbst-verschlüsselte Einträge eines Kontos ──────────────────────────────

var selbstPraefix = map[storage.RecordType]string{
	storage.RecordContacts: "contacts:", storage.RecordFeedGroups: "feedgroups:",
	storage.RecordNavPrefs: "navprefs:", storage.RecordPartnerKeys: "partnerkeys:",
}

func selbstText(r *storage.Record, ts string) []byte {
	return []byte("fundus-selbst|" + string(r.Type) + "|" + r.ID + "|" + ts + "|" + recText(r, "enc"))
}

// selbstSignieren: vor dem Speichern – das Konto unterschreibt seinen Eintrag.
func selbstSignieren(r *storage.Record, id *identity.Identity) {
	if r == nil || r.Data == nil || id == nil {
		return
	}
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	if sig, err := id.Sign(selbstText(r, ts)); err == nil {
		r.Data["ts"], r.Data["pub"], r.Data["sig"] = ts, id.PublicKeyHex, sig
	}
}

// selbstPruefen: Unterschriebene Einträge müssen zum Konto in der Kennung
// passen und dürfen nicht älter sein als der vorhandene. Einträge ohne
// Unterschrift (Altbestand) gelten nur, solange es keinen unterschriebenen gibt.
func selbstPruefen(neu, alt *storage.Record) bool {
	pre, ok := selbstPraefix[neu.Type]
	if !ok || !strings.HasPrefix(neu.ID, pre) || neu.Data == nil {
		return false
	}
	fid := strings.TrimPrefix(neu.ID, pre)
	altSig := alt != nil && alt.DeletedAt == nil && recText(alt, "sig") != ""
	if recText(neu, "sig") == "" {
		return !altSig
	}
	ts := recText(neu, "ts")
	if !identity.Verify(selbstText(neu, ts), recText(neu, "sig"), fid, recText(neu, "pub")) {
		return false
	}
	if altSig {
		n, _ := strconv.ParseInt(ts, 10, 64)
		a, _ := strconv.ParseInt(recText(alt, "ts"), 10, 64)
		if a > n {
			return false
		}
	}
	return true
}

// verzeichnisPruefungEinrichten: Prüfer anmelden und den Bestand einmal
// durchsehen (Einträge, die die Prüfung nicht bestehen, entfernen).
func (s *Server) verzeichnisPruefungEinrichten() {
	if s.store == nil {
		return
	}
	pruefer := map[storage.RecordType]func(neu, alt *storage.Record) bool{
		storage.RecordKeyDir: keydirPruefen, storage.RecordEmailDir: emaildirPruefen, storage.RecordNewsletterAbo: nlAboPruefen,
	}
	for t := range selbstPraefix {
		pruefer[t] = selbstPruefen
	}
	for t, p := range pruefer {
		s.store.SetValidator(t, p)
	}
	go func() {
		defer func() { _ = recover() }()
		time.Sleep(20 * time.Second)
		weg, bereinigt := 0, 0
		for _, t := range []storage.RecordType{storage.RecordKeyDir, storage.RecordEmailDir, storage.RecordNewsletterAbo} {
			recs, err := s.store.List(t)
			if err != nil {
				continue
			}
			for _, r := range recs {
				if r == nil || r.DeletedAt != nil {
					continue
				}
				vorher := len(r.Data)
				if !pruefer[t](r, nil) {
					if s.store.HardDelete(t, r.ID) == nil {
						weg++
					}
				} else if len(r.Data) != vorher { // unbelegte Wallet-Adresse entfernt
					if s.store.Put(r) == nil {
						bereinigt++
					}
				}
			}
		}
		if (weg > 0 || bereinigt > 0) && s.log != nil {
			s.log.Info("Verzeichnisse geprüft (R955)", zap.Int("entfernt", weg), zap.Int("bereinigt", bereinigt))
		}
	}()
}
