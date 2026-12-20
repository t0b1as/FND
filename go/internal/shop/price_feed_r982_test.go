package shop

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	"go.uber.org/zap"
)

type kaputtesNetz struct{ abrufe *atomic.Int32 }

func (k kaputtesNetz) RoundTrip(*http.Request) (*http.Response, error) {
	k.abrufe.Add(1)
	return nil, errors.New("kein Netz")
}

// R982: Ohne erreichbare Kursquelle und ohne früheren Kurs darf die Abfrage
// nicht abstürzen, und sie darf die Quellen nicht bei jeder Anfrage neu fragen.
func TestPriceFeedOhneQuelleR982(t *testing.T) {
	var abrufe atomic.Int32
	f := NewPriceFeed(PriceFeedConfig{}, zap.NewNop())
	f.client = &http.Client{Transport: kaputtesNetz{&abrufe}}
	for i := 0; i < 5; i++ {
		if _, _, err := f.SOLEUR(context.Background()); err == nil {
			t.Fatal("Kurs ohne Quelle geliefert")
		}
	}
	if n := abrufe.Load(); n < 1 || n > 3 {
		t.Fatalf("%d Abrufe für fünf Anfragen – erwartet einer je Quelle", n)
	}
}
