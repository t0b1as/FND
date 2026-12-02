package api

import (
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
	siegel, err := nlSiegeln(pub, []byte("hallo"))
	if err != nil {
		t.Fatal(err)
	}
	if k, err := nlOeffnen(priv, siegel); err != nil || string(k) != "hallo" {
		t.Fatal("öffnen", err)
	}
	if _, err := nlOeffnen(fremd, siegel); err == nil {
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
	if err := s.nlVeroeffentlichen(c, id, "Nutzer@Beispiel.de", pub); err != nil {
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
