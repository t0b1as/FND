package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestNewsletterR952(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	ms := &mailService{subsPath: filepath.Join(dir, "s.json"), cfgPath: filepath.Join(dir, "c.json"), subs: map[string]mailSub{}}
	ms.subs["a"] = mailSub{Address: "a@x.de", Confirmed: true}
	ms.subs["b"] = mailSub{Address: "b@x.de", NewsletterWunsch: true} // unbestätigt
	sub := ms.subs["a"]
	newsletterEinwilligen(&sub)
	ms.subs["a"] = sub
	l := ms.newsletterListe()
	if len(l) != 1 || l[0].Adresse != "a@x.de" || len(l[0].Token) != 32 || sub.NewsletterText == "" || sub.NewsletterAt == 0 {
		t.Fatalf("Liste %+v", l)
	}
	if ms.abmeldenPerToken(strings.Repeat("0", 32)) {
		t.Fatal("falsches Token")
	}
	if !ms.abmeldenPerToken(l[0].Token) || len(ms.newsletterListe()) != 0 || ms.subs["a"].NewsletterAt != 0 {
		t.Fatal("Abmelden")
	}
	if !gateIstLesbar(http.MethodPost, "/api/v1/mail/abmelden") || gateIstLesbar(http.MethodPost, "/api/v1/mail/newsletter") {
		t.Fatal("Zugang")
	}
	// Seite: GET meldet nicht ab
	r := gin.New()
	s := &Server{}
	r.GET("/x", s.newsletterAbmeldenSeite)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/x?t="+strings.Repeat("a", 32), nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "method=\"post\"") {
		t.Fatal(w.Body.String())
	}
}
