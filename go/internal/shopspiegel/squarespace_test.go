package shopspiegel

import (
	"strings"
	"testing"
)

const sqListe = `{"website":{"siteTitle":"x"},"collection":{"id":"c"},"items":[
 {"urlId":"koenigsegg-amg-titan-duftbaum","fullUrl":"/shop/p/koenigsegg-amg-titan-duftbaum"},
 {"urlId":"abc"}],"pagination":{"nextPage":true,"nextPageUrl":"/shop?offset=1700000000000"}}`

const sqNeu = `{"item":{"id":"6983","urlId":"rollschleifer","fullUrl":"/shop/p/rollschleifer","title":"Rollschleifer &amp; Block",
 "body":"<div class=\"sqs-html-content\"><p>Für <strong>Messer</strong>&nbsp;schleifen.</p><ul><li><p>15°</p></li><li><p>20°</p></li></ul><script>x()</script></div>",
 "categories":["Werkzeug"],"items":[{"assetUrl":"https://images.squarespace-cdn.com/content/v1/a/IMG_1.jpeg"},{"assetUrl":"https://images.squarespace-cdn.com/content/v1/a/IMG_2.jpeg?format=original"}],
 "structuredContent":{"productType":1,"variantOptionOrdering":["Farbe"],"variants":[
  {"attributes":{"Farbe":"Blau"},"priceMoney":{"currency":"EUR","value":"120.00"},"salePriceMoney":{"currency":"EUR","value":"99.99"},"onSale":true,"stock":{"unlimited":true}},
  {"attributes":{"Farbe":"Schwarz"},"priceMoney":{"currency":"EUR","value":"120.00"},"salePriceMoney":{"currency":"EUR","value":"0.00"},"onSale":false,"stock":{"unlimited":false,"quantity":2}}]}}}`

const sqAlt = `{"item":{"id":"1","urlId":"stl","title":"STL","excerpt":"<p>Datei</p>","assetUrl":"https://images.squarespace-cdn.com/x.png",
 "productType":2,"variants":[{"attributes":{},"price":599,"salePrice":0,"onSale":false,"unlimited":true,"qtyInStock":0}]}}`

const sqHTML = `<html><head><meta property="og:title" content="Koenigsegg AMG Titan Duftbaum — polymerschmie.de" />
<meta property="og:image" content="http://static1.squarespace.com/static/1/IMG_0838.jpeg?format=1500w" />
<meta property="product:price:amount" content="45.99" /><meta property="product:availability" content="instock" />
<meta property="og:description" content="Kurz" /></head><body>
<img data-src="https://images.squarespace-cdn.com/content/v1/1/IMG_0838.jpeg" /><img data-image="https://images.squarespace-cdn.com/content/v1/1/IMG_0837.jpeg?format=500w" />
<div class="product-description"><div class="sqs-html-content"><p>Fanartikel, kein offizielles Produkt. Lasergesintertes Titan.</p></div></div></body></html>`

func TestSquarespace(t *testing.T) {
	if !IstSquarespaceListe([]byte(sqListe)) || IstSquarespaceListe([]byte(`{"products":[]}`)) {
		t.Fatal("Erkennung")
	}
	pf, next, err := SquarespaceListe([]byte(sqListe))
	if err != nil || len(pf) != 2 || pf[0] != "/shop/p/koenigsegg-amg-titan-duftbaum" || pf[1] != "p/abc" || !strings.HasPrefix(next, "/shop?offset=") {
		t.Fatalf("Liste %v %q %v", pf, next, err)
	}
	p, err := SquarespaceProdukt([]byte(sqNeu), "https://www.polymerschmie.de/shop")
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Rollschleifer & Block" || p.Key != "rollschleifer" || p.Category != "Werkzeug" || p.Price != "99.99" || p.ComparePrice != "120.00" {
		t.Fatalf("Produkt %+v", p)
	}
	if p.URL != "https://www.polymerschmie.de/shop/p/rollschleifer" || len(p.Images) != 2 || !strings.HasSuffix(p.Images[0], "?format=1500w") {
		t.Fatalf("URL/Bilder %+v", p)
	}
	if len(p.Variants) != 2 || p.Variants[1].Name != "Schwarz" || p.Variants[1].Price != "120.00" || *p.Variants[1].Stock != 2 || p.Variants[0].Stock != nil {
		t.Fatalf("Varianten %+v", p.Variants)
	}
	if !strings.Contains(p.Description, "**Messer**") || !strings.Contains(p.Description, "- 15°") || strings.Contains(p.Description, "x()") {
		t.Fatalf("Text %q", p.Description)
	}
	a, err := SquarespaceProdukt([]byte(sqAlt), "https://x.de/shop")
	if err != nil || a.Price != "5.99" || !a.Digital || a.Variants != nil || a.Stock != nil || a.Description != "Datei" {
		t.Fatalf("Alt %+v %v", a, err)
	}
	h, err := SquarespaceHTML([]byte(sqHTML), "https://www.polymerschmie.de/shop/p/koenigsegg-amg-titan-duftbaum")
	if err != nil || h.Title != "Koenigsegg AMG Titan Duftbaum" || h.Price != "45.99" || h.Key != "koenigsegg-amg-titan-duftbaum" || len(h.Images) != 2 ||
		!strings.Contains(h.Description, "Titan") {
		t.Fatalf("HTML %+v %v", h, err)
	}
	// Durchgang bis zu den Fundus-Einträgen
	f := &Feed{Shop: "polymerschmie.de", Products: []Produkt{p, a, h}, Shipping: map[string]string{"DE": "4.90"}}
	z, _ := Zuordnung(StandardZuordnung)
	es, hw := Aufbereiten(f, Optionen{Zuordnung: z})
	if len(es) != 3 || len(hw) != 0 || es[0].Schluessel != "rollschleifer" || len(es[0].Varianten) != 2 || es[0].Bestand != -1 ||
		es[0].Varianten[1] != (Ausfuehrung{"Schwarz", 120, true}) || es[2].Schluessel != "koenigsegg-amg-titan-duftbaum" {
		t.Fatalf("Einträge %d %v", len(es), hw)
	}
}
