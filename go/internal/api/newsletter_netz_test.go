package api

import (
	"crypto/mlkem"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/fundus/node/internal/config"
	"github.com/fundus/node/internal/identity"
	"github.com/fundus/node/internal/storage"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"golang.org/x/crypto/curve25519"
)

func TestNewsletterNetzR953(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// Siegel: nur der richtige Schlüssel öffnet
	priv, fremd := make([]byte, 32), make([]byte, 32)
	priv[0], fremd[0] = 7, 9
	pub, _ := curve25519.X25519(priv, curve25519.Basepoint)
	siegel, err := nlSiegeln(pub, nil, []byte("hallo"))
	if err != nil {
		t.Fatal(err)
	}
	if k, err := nlOeffnen(priv, nil, siegel); err != nil || string(k) != "hallo" {
		t.Fatal("öffnen", err)
	}
	if _, err := nlOeffnen(fremd, nil, siegel); err == nil {
		t.Fatal("fremder Schlüssel öffnet")
	}
	if strings.Contains(siegel, "hallo") {
		t.Fatal("Klartext im Siegel")
	}

	// Nutzer-Node (kennt nur den öffentlichen Schlüssel) → Herausgeber-Node
	dir := t.TempDir()
	store, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: &config.Config{DataDir: dir}, store: store, log: zap.NewNop()}
	id, err := identity.DeriveFromWords(strings.Fields("abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about"))
	if err != nil {
		t.Skip("Identität nicht ableitbar: ", err)
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	if err := s.nlVeroeffentlichen(c, id, "Nutzer@Beispiel.de", pub, nil); err != nil {
		t.Fatal(err)
	}
	fid := strings.ToLower(id.FundusID)
	rec, _ := store.Get(storage.RecordNewsletterAbo, "nlabo:"+fid)
	if rec == nil || strings.Contains(strings.ToLower(rec.Data["siegel"].(string)), "beispiel") {
		t.Fatal("Eintrag fehlt oder Klartext")
	}
	// ohne Schlüssel: kein Herausgeber, keine Empfänger
	if s.nlNetzAbgleichen() != nil || s.nlNetzEmpfaenger() != nil {
		t.Fatal("ohne Schlüssel")
	}
	if err := os.WriteFile(s.nlSchluesselPfad(), []byte(hex.EncodeToString(priv)), 0o600); err != nil {
		t.Fatal(err)
	}
	offen := s.nlNetzAbgleichen()
	if len(offen) != 1 || offen[0] != fid {
		t.Fatalf("offen %v", offen)
	}
	if len(s.nlNetzEmpfaenger()) != 0 {
		t.Fatal("unbestätigt darf nichts bekommen")
	}
	tok := s.nlNetzLesen()[fid].Token
	// bestätigen
	r := gin.New()
	r.POST("/b", s.nlBestaetigen)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/b?t="+tok, nil))
	l := s.nlNetzEmpfaenger()
	if w.Code != 200 || len(l) != 1 || l[0].Adresse != "nutzer@beispiel.de" || !s.nlNetzGueltig(l[0]) {
		t.Fatalf("bestätigen %d %+v", w.Code, l)
	}
	// gefälschter Eintrag (Unterschrift passt nicht) wird ignoriert
	rec.Data["stand"] = "9999999999"
	_ = store.Put(rec)
	s.nlNetzAbgleichen()
	if len(s.nlNetzEmpfaenger()) != 1 {
		t.Fatal("Fälschung übernommen")
	}
	// Abmelden per Link gilt, auch wenn der Eintrag im Netz bleibt
	if !s.nlNetzAbmelden(tok) || len(s.nlNetzEmpfaenger()) != 0 {
		t.Fatal("abmelden")
	}
	s.nlNetzAbgleichen()
	if len(s.nlNetzEmpfaenger()) != 0 {
		t.Fatal("nach Abmeldung wieder dabei")
	}
	if !gateIstLesbar("POST", "/api/v1/mail/bestaetigen") || !gateIstOffen("/api/v1/newsletter/status") || gateIstOffen("/api/v1/newsletter/zustimmen") {
		t.Fatal("Zugang")
	}
}

func TestNewsletterSchluesselR954(t *testing.T) {
	if nlPubAus(nlHerausgeberEingebaut) == nil {
		t.Fatal("öffentlicher Herausgeber-Schlüssel fehlt im Release")
	}
}

func TestNewsletterSiegelPQR958(t *testing.T) {
	priv := make([]byte, 32)
	priv[0] = 7
	pub, _ := curve25519.X25519(priv, curve25519.Basepoint)
	dk, _ := mlkem.GenerateKey768()
	fremd, _ := mlkem.GenerateKey768()
	siegel, err := nlSiegeln(pub, dk.EncapsulationKey(), []byte("hallo"))
	if err != nil || !strings.HasPrefix(siegel, nlSiegelV2) {
		t.Fatal(err, siegel[:8])
	}
	if k, err := nlOeffnen(priv, dk, siegel); err != nil || string(k) != "hallo" {
		t.Fatal("öffnen", err)
	}
	// X25519 allein (gebrochene Kurve) reicht nicht
	if _, err := nlOeffnen(priv, nil, siegel); err == nil {
		t.Fatal("ohne ML-KEM geöffnet")
	}
	if _, err := nlOeffnen(priv, fremd, siegel); err == nil {
		t.Fatal("mit fremdem ML-KEM-Schlüssel geöffnet")
	}
	// alte Siegel (v1) bleiben lesbar, auch wenn der Herausgeber den ML-KEM-Teil hat
	alt, _ := nlSiegeln(pub, nil, []byte("alt"))
	if k, err := nlOeffnen(priv, dk, alt); err != nil || string(k) != "alt" {
		t.Fatal("v1", err)
	}
	// ganzer Weg hybrid: Konto versiegelt, Herausgeber mit beiden Teilen liest
	{
		store, err := storage.New(t.TempDir(), zap.NewNop())
		if err != nil {
			t.Fatal(err)
		}
		hs := &Server{cfg: &config.Config{DataDir: t.TempDir()}, store: store, log: zap.NewNop()}
		id := testIdent(t, "about")
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/", nil)
		if err := hs.nlVeroeffentlichen(c, id, "pq@beispiel.de", pub, dk.EncapsulationKey()); err != nil {
			t.Fatal(err)
		}
		// Herausgeber nur mit X25519: Eintrag bleibt unlesbar
		_ = os.WriteFile(hs.nlSchluesselPfad(), []byte(hex.EncodeToString(priv)+"\n"), 0o600)
		if len(hs.nlNetzAbgleichen()) != 0 {
			t.Fatal("hybrid versiegelter Eintrag ohne ML-KEM gelesen")
		}
	}
	// eingebauter Schlüssel dieses Releases: beide Teile vorhanden und gültig
	if nlPubAus(nlHerausgeberEingebaut) == nil || nlKEMPubAus(nlHerausgeberEingebaut) == nil {
		t.Fatal("newsletter_herausgeber.pub: ML-KEM-Teil fehlt")
	}
	// Schlüsseldatei mit beiden Teilen → Node ist Herausgeber mit ML-KEM
	seed := make([]byte, mlkem.SeedSize)
	seed[3] = 9
	s := &Server{cfg: &config.Config{DataDir: t.TempDir()}}
	_ = os.WriteFile(s.nlSchluesselPfad(), []byte(hex.EncodeToString(priv)+" "+hex.EncodeToString(seed)+"\n"), 0o600)
	if s.nlEigenerSchluessel() == nil || s.nlEigenerKEM() == nil {
		t.Fatal("Schlüsseldatei nicht gelesen")
	}
	if nlPubAus(nlHerausgeberEingebaut) == nil { // sonst gilt der eingebaute
		if s.nlKEMPub() == nil {
			t.Fatal("eigener ML-KEM-Schlüssel nicht genutzt")
		}
	}
}
