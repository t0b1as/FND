package api

import (
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/fundus/node/internal/chain"
	"github.com/fundus/node/internal/identity"
	"github.com/fundus/node/internal/storage"
	"go.uber.org/zap"
)

func testIdent(t *testing.T, letztes string) *identity.Identity {
	id, err := identity.DeriveFromWords(strings.Fields("abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon " + letztes))
	if err != nil {
		t.Skip("Identität nicht ableitbar: ", err)
	}
	return id
}

func kopie(r *storage.Record) *storage.Record {
	b, _ := json.Marshal(r)
	var n storage.Record
	_ = json.Unmarshal(b, &n)
	return &n
}

func TestVerzeichnisPruefungR955(t *testing.T) {
	opfer, taeter := testIdent(t, "about"), testIdent(t, "zoo")
	store, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{store: store, log: zap.NewNop()}
	store.SetValidator(storage.RecordKeyDir, keydirPruefen)
	store.SetValidator(storage.RecordEmailDir, emaildirPruefen)
	store.SetValidator(storage.RecordContacts, selbstPruefen)

	// echter Eintrag des Opfers mit Wallet
	wk, _ := crypto.GenerateKey()
	opfer.SetChainKey(wk)
	fid, wallet := strings.ToLower(opfer.FundusID), strings.ToLower(opfer.ChainAddr())
	x := opfer.X25519PublicKeyHex()
	sig, _ := opfer.Sign([]byte(fid + "|" + x))
	wsig, csig := keydirUnterschriften(opfer, fid, wallet)
	if wsig == "" || csig == "" {
		t.Fatal("Unterschriften fehlen")
	}
	echt := &storage.Record{ID: "keydir:" + fid, Type: storage.RecordKeyDir,
		Data: map[string]any{"fundus_id": fid, "x25519": x, "ed25519": opfer.PublicKeyHex, "sig": sig, "wallet_address": wallet, "wsig": wsig}}
	if err := store.Put(kopie(echt)); err != nil {
		t.Fatal(err)
	}
	unterWallet := &storage.Record{ID: "keydir:" + wallet, Type: storage.RecordKeyDir,
		Data: map[string]any{"fundus_id": fid, "x25519": x, "ed25519": opfer.PublicKeyHex, "sig": sig, "wsig": wsig, "csig": csig}}
	if err := store.Put(kopie(unterWallet)); err != nil {
		t.Fatal("Eintrag unter der Wallet-Adresse:", err)
	}

	// 1. fremder Schlüssel unter der Fundus-ID des Opfers
	f := kopie(echt)
	f.Data["x25519"] = taeter.X25519PublicKeyHex()
	if store.Put(f) == nil {
		t.Fatal("fremder X25519-Schlüssel angenommen")
	}
	// 2. Wallet-Adresse ausgetauscht: wird entfernt, die belegte bleibt
	tw, _ := crypto.GenerateKey()
	f = kopie(echt)
	f.Data["wallet_address"] = strings.ToLower(chain.PubkeyToAddress(&tw.PublicKey).Hex())
	_ = store.PutSynced(f)
	if a, _, _ := s.resolvePayee(fid); strings.ToLower(a.Hex()) != wallet {
		t.Fatalf("Zahlung umgeleitet: %s", a.Hex())
	}
	// 3. Täter beansprucht die Wallet-Adresse des Opfers für sein Konto
	tf := strings.ToLower(taeter.FundusID)
	tsig, _ := taeter.Sign([]byte(tf + "|" + taeter.X25519PublicKeyHex()))
	twsig, _ := taeter.Sign(keydirWalletText(tf, wallet))
	tcs, _ := chain.SignMessage("keydir", keydirChainText(wallet, tf), tw)
	f = &storage.Record{ID: "keydir:" + wallet, Type: storage.RecordKeyDir,
		Data: map[string]any{"fundus_id": tf, "x25519": taeter.X25519PublicKeyHex(), "ed25519": taeter.PublicKeyHex, "sig": tsig, "wsig": twsig, "csig": hex.EncodeToString(tcs)}}
	if store.Put(f) == nil {
		t.Fatal("fremde Wallet-Adresse beansprucht")
	}
	// 4. Antwort auf eine Schlüsselanfrage mit ganz anderem Eintrag
	raw, _ := json.Marshal(&storage.Record{ID: "listing-1", Type: storage.RecordListing, Data: map[string]any{"x25519": x}})
	if s.keydirAusNetz(raw, fid) != nil {
		t.Fatal("fremder Record-Typ über die Schlüsselanfrage angenommen")
	}
	raw, _ = json.Marshal(echt)
	if s.keydirAusNetz(raw, fid) == nil || s.keydirAusNetz(raw, tf) != nil {
		t.Fatal("keydirAusNetz")
	}
	// 5. Löschmarke aus dem Netz
	f = kopie(echt)
	jetzt := f.UpdatedAt
	f.DeletedAt = &jetzt
	_ = store.PutSynced(f)
	if r, _ := store.Get(storage.RecordKeyDir, "keydir:"+fid); r == nil || r.DeletedAt != nil {
		t.Fatal("Eintrag aus dem Netz gelöscht")
	}

	// E-Mail-Verzeichnis: belegte Adresse nicht übernehmbar
	mail := "opfer@beispiel.de"
	eid := "emaildir:" + hex.EncodeToString(blake3EmailKey(mail))
	es, _ := opfer.Sign([]byte(mail + "|" + fid))
	if err := store.Put(&storage.Record{ID: eid, Type: storage.RecordEmailDir, Data: map[string]any{"email": mail, "fundus_id": fid, "pub_key": opfer.PublicKeyHex, "sig": es}}); err != nil {
		t.Fatal(err)
	}
	ts, _ := taeter.Sign([]byte(mail + "|" + tf))
	if store.Put(&storage.Record{ID: eid, Type: storage.RecordEmailDir, Data: map[string]any{"email": mail, "fundus_id": tf, "pub_key": taeter.PublicKeyHex, "sig": ts}}) == nil {
		t.Fatal("E-Mail-Zuordnung übernommen")
	}

	// Kontakte: unterschrieben; Datenmüll und alte Fassungen bleiben draußen
	k := &storage.Record{ID: "contacts:" + fid, Type: storage.RecordContacts, Data: map[string]any{"enc": "aa", "owner": fid}}
	selbstSignieren(k, opfer)
	if err := store.Put(kopie(k)); err != nil {
		t.Fatal(err)
	}
	if store.Put(&storage.Record{ID: "contacts:" + fid, Type: storage.RecordContacts, Data: map[string]any{"enc": "ff", "owner": fid}}) == nil {
		t.Fatal("unsignierter Eintrag überschreibt signierten")
	}
	m := &storage.Record{ID: "contacts:" + fid, Type: storage.RecordContacts, Data: map[string]any{"enc": "ff", "owner": fid}}
	selbstSignieren(m, taeter)
	if store.Put(m) == nil {
		t.Fatal("fremde Unterschrift angenommen")
	}
	alt := kopie(k)
	neu := &storage.Record{ID: "contacts:" + fid, Type: storage.RecordContacts, Data: map[string]any{"enc": "bb", "owner": fid}}
	selbstSignieren(neu, opfer)
	neu.Data["ts"] = "99999999999999"
	sg, _ := opfer.Sign(selbstText(neu, "99999999999999"))
	neu.Data["sig"] = sg
	if err := store.Put(neu); err != nil {
		t.Fatal(err)
	}
	if store.Put(alt) == nil {
		t.Fatal("alte Fassung zurückgespielt")
	}
}
