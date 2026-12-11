package api

import (
	"context"
	"testing"
	"time"

	"github.com/fundus/node/internal/config"
	"github.com/fundus/node/internal/storage"
	"go.uber.org/zap"
)

func TestShopZusammenfuehrenR961(t *testing.T) {
	store, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: &config.Config{DataDir: t.TempDir()}, store: store, log: zap.NewNop()}
	me := s.nodeID()
	t0 := time.Now().Add(-time.Hour)
	leg := func(id, key, titel string, preis float64, menge int, alter int, text string) {
		if err := store.Put(&storage.Record{ID: id, Type: storage.RecordListing, OwnerID: me, CreatedAt: t0.Add(time.Duration(alter) * time.Minute),
			Data: map[string]any{"title": titel, "description": text, "price": preis, "price_min": preis, "price_max": preis,
				"quantity": float64(menge), "sold": menge <= 0, "shop_key": key, "category": "Werkzeug",
				"keywords": []any{"Werkzeug", "polymerschmie.de", titel[len(titel)-4:]}, "image_hashes": []any{"aa"}}}); err != nil {
			t.Fatal(err)
		}
	}
	abs := "<p><b>Ausführung:</b> Blau</p><p>Text</p>"
	leg("a1", "rollschleifer:Blau", "Rollschleifer – Blau", 99.99, 3, 0, abs)
	leg("a2", "rollschleifer:Schwarz", "Rollschleifer – Schwarz", 109.99, 0, 1, "<p><b>Ausführung:</b> Schwarz</p><p>Text</p>")
	leg("a3", "rollschleifer:Rot", "Rollschleifer – Rot", 104.5, 2, 2, "<p><b>Ausführung:</b> Rot</p><p>Text</p>")
	leg("a4", "rollschleifer:Blau", "Rollschleifer – Blau", 99.99, 3, 30, abs) // doppelt (Ausfall mitten im Import)
	leg("b1", "halter", "Halter", 19.9, 5, 3, "<p>x</p>")
	leg("b2", "halter", "Halter", 19.9, 5, 31, "<p>x</p>")                                           // doppelt
	leg("c1", "duftbaum:Titan", "Duftbaum – Titan", 45.99, 10, 4, "<p><b>Ausführung:</b> Titan</p>") // nur eine Variante
	// fremdes Angebot und eines ohne shop_key bleiben unberührt
	_ = store.Put(&storage.Record{ID: "x1", Type: storage.RecordListing, OwnerID: "anderer", Data: map[string]any{"title": "Fremd", "shop_key": "halter"}})
	_ = store.Put(&storage.Record{ID: "x2", Type: storage.RecordListing, OwnerID: me, Data: map[string]any{"title": "Eigenes ohne Shop"}})

	ablage := map[string]*shopSpiegelEintrag{
		"rollschleifer:Blau":    {ListingID: "a4", Bilder: map[string]string{"u1": "aa"}, Vorschau: map[string]string{"aa": "v"}},
		"rollschleifer:Schwarz": {ListingID: "a2", Bilder: map[string]string{"u2": "bb"}},
		"halter":                {ListingID: "b2", Fingerabdruck: "fp"},
	}
	erg := s.shopZusammenfuehren(context.Background(), ablage)
	if erg.Zusammen != 1 || erg.Entfernt != 4 || len(erg.Hinweise) != 0 {
		t.Fatalf("Ergebnis %+v", erg)
	}
	da := func(id string) *storage.Record {
		r, _ := store.Get(storage.RecordListing, id)
		if r != nil && r.DeletedAt != nil {
			return nil
		}
		return r
	}
	for _, id := range []string{"a2", "a3", "a4", "b2"} {
		if da(id) != nil {
			t.Fatalf("%s nicht entfernt", id)
		}
	}
	for _, id := range []string{"a1", "b1", "c1", "x1", "x2"} {
		if da(id) == nil {
			t.Fatalf("%s fehlt", id)
		}
	}
	a := da("a1")
	vs := variantenLesen(a.Data)
	if a.Data["title"] != "Rollschleifer" || a.Data["shop_key"] != "rollschleifer" || a.Data["description"] != "<p>Text</p>" || len(vs) != 3 ||
		vs[0] != (listingVariante{"Blau", 99.99, false}) || vs[1] != (listingVariante{"Schwarz", 109.99, true}) || vs[2] != (listingVariante{"Rot", 104.5, false}) {
		t.Fatalf("Angebot %+v / %+v", a.Data, vs)
	}
	if listingQuantity(a.Data) != 5 || a.Data["price_min"] != 99.99 || a.Data["price_max"] != 104.5 || a.Data["sold"] != false {
		t.Fatalf("Bestand/Preis %v %v %v %v", a.Data["quantity"], a.Data["price_min"], a.Data["price_max"], a.Data["sold"])
	}
	for _, k := range a.Data["keywords"].([]any) {
		if k == "Blau" {
			t.Fatal("Variantenname noch als Stichwort")
		}
	}
	if c := da("c1"); c.Data["shop_key"] != "duftbaum" || c.Data["title"] != "Duftbaum – Titan" || len(variantenLesen(c.Data)) != 0 {
		t.Fatalf("Einzelvariante %+v", c.Data)
	}
	// Ablage: ein Eintrag je Produkt, Bilder übernommen
	if len(ablage) != 3 || ablage["rollschleifer"] == nil || ablage["rollschleifer"].ListingID != "a1" || ablage["rollschleifer"].Bilder["u2"] != "bb" ||
		ablage["rollschleifer"].Bilder["u1"] != "aa" || ablage["halter"].ListingID != "b1" || ablage["duftbaum"].ListingID != "c1" {
		t.Fatalf("Ablage %+v", ablage)
	}
	// zweiter Lauf ändert nichts mehr
	if e2 := s.shopZusammenfuehren(context.Background(), ablage); e2.Zusammen+e2.Entfernt != 0 {
		t.Fatalf("zweiter Lauf %+v", e2)
	}

	// Preis der gewählten Ausführung
	if p, hat, err := variantePreis(a.Data, "rot"); !hat || err != nil || p != 104.5 {
		t.Fatal("Preis Rot", p, hat, err)
	}
	if _, _, err := variantePreis(a.Data, "Schwarz"); err == nil {
		t.Fatal("nicht erhältliche Ausführung kaufbar")
	}
	if _, _, err := variantePreis(a.Data, ""); err == nil {
		t.Fatal("ohne Auswahl kaufbar")
	}
	if _, hat, _ := variantePreis(da("b1").Data, ""); hat {
		t.Fatal("Angebot ohne Ausführungen")
	}
	// Prüfung der Eingabe
	for _, falsch := range []any{[]any{map[string]any{"name": "A", "price": 0.0}}, []any{map[string]any{"name": "A", "price": 1.0}, map[string]any{"name": "a", "price": 2.0}},
		[]any{map[string]any{"name": "<b>", "price": 1.0}}, "text"} {
		if variantenNorm(map[string]any{"variants": falsch}) == nil {
			t.Fatalf("angenommen: %v", falsch)
		}
	}
	b := map[string]any{"price": 1.0, "variants": []any{map[string]any{"name": " Groß  XL ", "price": 12.0}, map[string]any{"name": "Klein", "price": 9.5, "aus": true}}}
	if err := variantenNorm(b); err != nil || b["price_min"] != 12.0 || b["price_max"] != 12.0 || variantenLesen(b)[0].Name != "Groß XL" {
		t.Fatalf("Norm %v %+v", err, b)
	}
}

func TestVariantenPayPalR961(t *testing.T) {
	store, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: &config.Config{DataDir: t.TempDir()}, store: store, log: zap.NewNop()}
	d := map[string]any{"title": "Halter", "paypal": "verkauf@beispiel.de", "delivery": "shipping", "shipping_cost": 4.9, "quantity": float64(3),
		"variants": []any{map[string]any{"name": "Kurz", "price": 10.0}, map[string]any{"name": "Lang", "price": 15.0}, map[string]any{"name": "Extra", "price": 20.0, "aus": true}}}
	variantenAnwenden(d)
	if d["price_min"] != 10.0 || d["price_max"] != 15.0 {
		t.Fatalf("Preisfelder %v %v", d["price_min"], d["price_max"])
	}
	_ = store.Put(&storage.Record{ID: "h1", Type: storage.RecordListing, OwnerID: "n", Data: d})
	pos, _, err := s.mpPositionenPruefen([]mpPosition{{ListingID: "h1", Anzahl: 1, Versand: true, Variante: "Lang"}, {ListingID: "h1", Anzahl: 2, Versand: true, Variante: "kurz"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(pos) != 2 || pos[0].EinzelEUR != 15 || pos[0].Titel != "Halter – Lang" || pos[0].VersandEUR != 4.9 || pos[1].EinzelEUR != 10 || pos[1].VersandEUR != 0 {
		t.Fatalf("Positionen %+v", pos)
	}
	for _, falsch := range [][]mpPosition{
		{{ListingID: "h1", Anzahl: 1}},                                                                   // keine Ausführung gewählt
		{{ListingID: "h1", Anzahl: 1, Variante: "Extra"}},                                                // nicht erhältlich
		{{ListingID: "h1", Anzahl: 1, Variante: "Gibtsnicht"}},                                           //
		{{ListingID: "h1", Anzahl: 2, Variante: "Lang"}, {ListingID: "h1", Anzahl: 2, Variante: "Kurz"}}, // zusammen mehr als der Bestand
		{{ListingID: "h1", Anzahl: 1, Variante: "Lang"}, {ListingID: "h1", Anzahl: 1, Variante: "lang"}}, // dieselbe zweimal
	} {
		if _, _, err := s.mpPositionenPruefen(falsch); err == nil {
			t.Fatalf("angenommen: %+v", falsch)
		}
	}
}

func TestShopOriginalNachziehenR965(t *testing.T) {
	store, err := storage.New(t.TempDir(), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: &config.Config{DataDir: t.TempDir()}, store: store, log: zap.NewNop()}
	me := s.nodeID()
	for _, id := range []string{"a", "b"} {
		_ = store.Put(&storage.Record{ID: id, Type: storage.RecordListing, OwnerID: me, Data: map[string]any{"title": "T " + id, "price_min": 5.0,
			"quantity": float64(1), "shop_key": id, "shop_canonical": true, "shop_url": "https://www.beispiel.de/shop/" + id}})
	}
	ctx := context.Background()
	// Shop läuft, Einstellung an: nichts ändern
	if n := s.shopOriginalNachziehen(ctx, shopSpiegelConfig{FeedURL: "https://www.beispiel.de/shop", Canonical: true}); n != 0 {
		t.Fatal("geändert trotz Einstellung", n)
	}
	// Einstellung aus: Original-Verweis weg, Verweis auf die Produktseite bleibt
	if n := s.shopOriginalNachziehen(ctx, shopSpiegelConfig{FeedURL: "https://www.beispiel.de/shop"}); n != 2 {
		t.Fatal("nicht nachgezogen", n)
	}
	r, _ := store.Get(storage.RecordListing, "a")
	if r.Data["shop_canonical"] != false || r.Data["shop_url"] == nil {
		t.Fatalf("%+v", r.Data)
	}
	// Shop gibt es nicht mehr: auch der Verweis verschwindet – selbst wenn der Haken noch sitzt
	if n := s.shopOriginalNachziehen(ctx, shopSpiegelConfig{Canonical: true}); n != 2 {
		t.Fatal("Verweis nicht entfernt", n)
	}
	r, _ = store.Get(storage.RecordListing, "b")
	if _, hat := r.Data["shop_url"]; hat || r.Data["shop_canonical"] != false {
		t.Fatalf("%+v", r.Data)
	}
	if n := s.shopOriginalNachziehen(ctx, shopSpiegelConfig{}); n != 0 {
		t.Fatal("zweiter Lauf ändert noch", n)
	}
}
