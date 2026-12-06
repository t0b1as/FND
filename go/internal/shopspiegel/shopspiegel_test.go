package shopspiegel

import (
	"strings"
	"testing"
)

const beispiel = `{"shop":"polymerschmie.de","url":"https://shop.example.de","currency":"EUR",
 "shipping":{"DE":"4.90","AT":"9.90"},"free_shipping_from":"50.00","products":[
 {"id":2,"slug":"rollschleifer","url":"https://shop.example.de/p/rollschleifer","title":"Rollschleifer","description":"Text **fett**\n\n- a\n- b <x>",
  "category":"Werkzeug","price":"99.99","compare_price":"120.00","currency":"EUR","digital":false,
  "images":["/media/a.jpg","https://cdn.example.de/b.jpg","javascript:alert(1)"],"in_stock":true,"stock":null,
  "variants":[{"name":"Blau","price":"99.99","in_stock":true,"stock":null},{"name":"Schwarz","price":"109.99","in_stock":false,"stock":0}]},
 {"id":5,"slug":"stl","url":"https://shop.example.de/p/stl","title":"STL-Datei","description":"","category":"STL","price":"5.99",
  "compare_price":null,"digital":true,"images":[],"in_stock":true,"stock":null,"variants":[]},
 {"id":7,"slug":"halter","url":"https://shop.example.de/p/halter","title":"Halter","description":"","category":"Zero FXS","price":"19,90",
  "compare_price":null,"digital":false,"images":[],"in_stock":true,"stock":3,"variants":[]},
 {"id":8,"slug":"kaputt","url":"","title":"Ohne Preis","price":"abc","variants":[]}
]}`

func TestAufbereiten(t *testing.T) {
	f, err := Lesen([]byte(beispiel))
	if err != nil {
		t.Fatal(err)
	}
	z, fehler := Zuordnung(StandardZuordnung + "\nkaputte zeile")
	if len(fehler) != 1 {
		t.Fatalf("erwartet 1 Fehler, %v", fehler)
	}
	es, hinweise := Aufbereiten(f, Optionen{Zuordnung: z})
	if len(hinweise) != 1 || !strings.Contains(hinweise[0], "Ohne Preis") {
		t.Fatalf("hinweise %v", hinweise)
	}
	if len(es) != 3 {
		t.Fatalf("erwartet 3 Einträge (ein Angebot je Produkt), %d", len(es))
	}
	b := es[0]
	if b.Schluessel != "2" || b.Titel != "Rollschleifer" || b.Preis != 99.99 || b.Streichpreis != 120 || b.Bestand != -1 {
		t.Fatalf("Produkt mit Ausführungen falsch: %+v", b)
	}
	if len(b.Varianten) != 2 || b.Varianten[0] != (Ausfuehrung{"Blau", 99.99, true}) || b.Varianten[1] != (Ausfuehrung{"Schwarz", 109.99, false}) {
		t.Fatalf("Ausführungen %+v", b.Varianten)
	}
	if b.Versand != 0 { // ab 50 € frei
		t.Fatalf("Versand frei erwartet, %v", b.Versand)
	}
	if len(b.Bilder) != 2 || b.Bilder[0] != "https://shop.example.de/media/a.jpg" {
		t.Fatalf("Bilder %v", b.Bilder)
	}
	if !strings.Contains(b.Beschreibung, "<b>fett</b>") || !strings.Contains(b.Beschreibung, "<li>b &lt;x&gt;</li>") ||
		strings.Contains(b.Beschreibung, "Ausführung:") {
		t.Fatalf("HTML %q", b.Beschreibung)
	}
	if es[1].Kategorie != "3D-Druck" || !es[1].Digital || es[1].Versand != 0 {
		t.Fatalf("STL %+v", es[1])
	}
	if es[2].Kategorie != "Ersatzteile" || es[2].Bestand != 3 || es[2].Versand != 4.90 || es[2].Preis != 19.90 {
		t.Fatalf("Halter %+v", es[2])
	}
	if es[0].Fingerabdruck() == es[1].Fingerabdruck() || es[0].Fingerabdruck() != es[0].Fingerabdruck() {
		t.Fatal("Fingerabdruck")
	}
	if es[0].Fingerabdruck("x") == es[0].Fingerabdruck("y") {
		t.Fatal("Fingerabdruck extra")
	}
}

func TestKategorie(t *testing.T) {
	z, _ := Zuordnung("Dyson = haushalt")
	if Kategorie("dyson", z) != "Haushalt" || Kategorie("Werkzeug", nil) != "Werkzeug" ||
		Kategorie("Neu & Anders", nil) != "Neu & Anders" || Kategorie("", nil) != "Sonstiges" {
		t.Fatal("Kategorie")
	}
}

func TestEuro(t *testing.T) {
	for in, want := range map[string]float64{"9.90": 9.9, "9,90": 9.9, "1.234,50": 1234.5, " 12 € ": 12} {
		if v, err := Euro(in); err != nil || v != want {
			t.Fatalf("%q → %v %v", in, v, err)
		}
	}
	for _, in := range []string{"", "-1", "x", "NaN"} {
		if _, err := Euro(in); err == nil {
			t.Fatalf("%q sollte Fehler sein", in)
		}
	}
}

func TestLesenFremdwaehrung(t *testing.T) {
	if _, err := Lesen([]byte(`{"currency":"USD","products":[]}`)); err == nil {
		t.Fatal("USD muss abgelehnt werden")
	}
	if _, err := Lesen([]byte(`{"x":1}`)); err == nil {
		t.Fatal("ohne products muss abgelehnt werden")
	}
}
