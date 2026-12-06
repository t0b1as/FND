// Package shopspiegel bildet einen eigenen Webshop im Fundus-Marktplatz ab
// (R959).
//
// Der Shop (z.B. polymerschmie.de) stellt unter /feed.json seine Produkte
// bereit. Dieses Paket liest den Feed und bereitet ihn zu Fundus-Angeboten
// auf: Je Produkt EIN Angebot; Varianten werden zu dessen Ausführungen mit
// eigenem Preis (R961 – vorher je Variante ein Angebot). Shop-Kategorien werden auf Fundus-Kategorien abgebildet und
// der Beschreibungstext des Shops wird zu dem einfachen HTML, das der
// Marktplatz anzeigt.
//
// Reine Logik ohne Netz, Speicher oder Node – das Anlegen und Abgleichen der
// Angebote macht internal/api/shop_spiegel.go.
package shopspiegel

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Feed ist das Format von /feed.json des Shops.
type Feed struct {
	Shop             string            `json:"shop"`
	URL              string            `json:"url"`
	Currency         string            `json:"currency"`
	Shipping         map[string]string `json:"shipping"`           // Land → Versandkosten ("4.90")
	FreeShippingFrom string            `json:"free_shipping_from"` // "" oder "0.00" = keine Grenze
	Products         []Produkt         `json:"products"`
}

// Produkt ist ein Artikel des Shops.
type Produkt struct {
	ID           int        `json:"id"`
	Key          string     `json:"key,omitempty"` // statt ID (z.B. Squarespace-urlId)
	Slug         string     `json:"slug"`
	URL          string     `json:"url"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	Category     string     `json:"category"`
	Price        string     `json:"price"`
	ComparePrice string     `json:"compare_price"`
	Currency     string     `json:"currency"`
	Digital      bool       `json:"digital"`
	Images       []string   `json:"images"`
	InStock      bool       `json:"in_stock"`
	Stock        *int       `json:"stock"` // nil = unbegrenzt
	Variants     []Variante `json:"variants"`
	UpdatedAt    string     `json:"updated_at"`
}

// Variante ist eine Ausführung eines Produkts mit eigenem Preis/Bestand.
type Variante struct {
	Name    string `json:"name"`
	Price   string `json:"price"`
	InStock bool   `json:"in_stock"`
	Stock   *int   `json:"stock"`
}

// Eintrag ist ein künftiges Fundus-Angebot.
type Eintrag struct {
	Schluessel    string        // stabil: "<id>" (bis R960 je Variante "<id>:<Variante>")
	Titel         string        //
	Beschreibung  string        // HTML (p, ul, li, b, br)
	ShopKategorie string        //
	Kategorie     string        // Fundus-Kategorie
	Preis         float64       // EUR = FND
	Streichpreis  float64       // 0 = keiner
	Bestand       int           // -1 = unbegrenzt
	Bilder        []string      // absolute URLs
	URL           string        // Produktseite im Shop
	Versand       float64       // Versandkosten (Inland)
	Digital       bool          //
	Stichworte    []string      //
	Varianten     []Ausfuehrung // leer = Produkt ohne Auswahl
}

// Ausfuehrung ist eine wählbare Variante eines Angebots.
type Ausfuehrung struct {
	Name       string
	Preis      float64
	Verfuegbar bool
}

// Lesen prüft und dekodiert den Feed.
func Lesen(daten []byte) (*Feed, error) {
	var f Feed
	if err := json.Unmarshal(daten, &f); err != nil {
		return nil, fmt.Errorf("Feed ist kein gültiges JSON: %w", err)
	}
	if f.Products == nil {
		return nil, errors.New("Feed enthält keine Produktliste (products)")
	}
	if f.Currency != "" && !strings.EqualFold(f.Currency, "EUR") {
		return nil, fmt.Errorf("Feed in %s – Fundus rechnet 1 FND = 1 EUR", f.Currency)
	}
	return &f, nil
}

// Euro liest "9.90", "9,90" oder "1.234,50".
func Euro(s string) (float64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "€", ""), " ", ""))
	if s == "" {
		return 0, errors.New("leer")
	}
	if strings.Contains(s, ",") {
		s = strings.ReplaceAll(s, ".", "")
		s = strings.ReplaceAll(s, ",", ".")
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("ungültiger Betrag %q", s)
	}
	return math.Round(v*100) / 100, nil
}

// StandardKategorien sind die festen Kategorien des Marktplatzes
// (Schreibweise wie im Formular).
var StandardKategorien = []string{
	"Elektronik", "Möbel", "Kleidung", "Fahrzeug", "Immobilie", "Werkzeug",
	"Haushalt", "Sport", "Ersatzteile", "Zubehör", "3D-Druck", "Sonstiges",
}

// StandardZuordnung: Vorschlag für polymerschmie.de, im Einstellungsfeld
// änderbar. Eine Zeile je Kategorie: "Shop-Kategorie = Fundus-Kategorie".
const StandardZuordnung = `Badezimmer = Haushalt
Dyson = Haushalt
EK Archery Adder = Sport
Mey Interceptor = Sport
STL = 3D-Druck
Werkzeug = Werkzeug
Zero FXS = Ersatzteile
Zubehör = Zubehör`

// Zuordnung liest den Textblock. Kommentare mit #, Groß-/Kleinschreibung
// egal. Fehlerhafte Zeilen werden gemeldet, aber nicht übernommen.
func Zuordnung(text string) (map[string]string, []string) {
	out := map[string]string{}
	var fehler []string
	for i, z := range strings.Split(text, "\n") {
		z = strings.TrimSpace(z)
		if z == "" || strings.HasPrefix(z, "#") {
			continue
		}
		teile := strings.SplitN(z, "=", 2)
		if len(teile) != 2 {
			teile = strings.SplitN(z, "→", 2)
		}
		if len(teile) != 2 || strings.TrimSpace(teile[0]) == "" || strings.TrimSpace(teile[1]) == "" {
			fehler = append(fehler, fmt.Sprintf("Zeile %d: „%s“ – erwartet „Shop-Kategorie = Fundus-Kategorie“", i+1, z))
			continue
		}
		ziel := strings.TrimSpace(teile[1])
		if len(ziel) > 40 {
			fehler = append(fehler, fmt.Sprintf("Zeile %d: Kategorie länger als 40 Zeichen", i+1))
			continue
		}
		out[strings.ToLower(strings.TrimSpace(teile[0]))] = ziel
	}
	return out, fehler
}

// Kategorie bildet eine Shop-Kategorie ab: erst die Zuordnung, dann eine
// gleichnamige Standardkategorie, sonst bleibt der Name als eigene Kategorie
// (Fundus erlaubt eigene Kategorien, R555). Ohne Kategorie: Sonstiges.
func Kategorie(shopKat string, zuordnung map[string]string) string {
	k := strings.TrimSpace(shopKat)
	if k == "" {
		return "Sonstiges"
	}
	if z, ok := zuordnung[strings.ToLower(k)]; ok {
		return Standardschreibweise(z)
	}
	return Standardschreibweise(k)
}

// Standardschreibweise: "werkzeug" → "Werkzeug"; fremde Namen unverändert.
func Standardschreibweise(k string) string {
	for _, s := range StandardKategorien {
		if strings.EqualFold(s, k) {
			return s
		}
	}
	if len(k) > 40 {
		k = k[:40]
	}
	return k
}

var fettMuster = regexp.MustCompile(`\*\*(.+?)\*\*`)

// TextZuHTML wandelt das einfache Textformat des Shops (Leerzeile = Absatz,
// „- “ = Liste, „## “ = Zwischenüberschrift, **fett**) in das HTML, das der
// Marktplatz zulässt. Alles andere wird maskiert.
func TextZuHTML(text string) string {
	inline := func(s string) string {
		s = html.EscapeString(s)
		return fettMuster.ReplaceAllString(s, "<b>$1</b>")
	}
	var out []string
	text = strings.ReplaceAll(text, "\r\n", "\n")
	for _, block := range regexp.MustCompile(`\n\s*\n`).Split(strings.TrimSpace(text), -1) {
		zeilen := strings.Split(block, "\n")
		if len(zeilen) == 0 || strings.TrimSpace(block) == "" {
			continue
		}
		liste := true
		for _, z := range zeilen {
			t := strings.TrimSpace(z)
			if !strings.HasPrefix(t, "- ") && !strings.HasPrefix(t, "• ") {
				liste = false
				break
			}
		}
		if liste {
			var li []string
			for _, z := range zeilen {
				t := strings.TrimSpace(z)
				li = append(li, "<li>"+inline(strings.TrimSpace(t[len(strings.Fields(t)[0]):]))+"</li>")
			}
			out = append(out, "<ul>"+strings.Join(li, "")+"</ul>")
			continue
		}
		if strings.HasPrefix(zeilen[0], "## ") {
			out = append(out, "<p><b>"+inline(strings.TrimSpace(zeilen[0][3:]))+"</b></p>")
			zeilen = zeilen[1:]
			if len(zeilen) == 0 {
				continue
			}
		}
		var teile []string
		for _, z := range zeilen {
			teile = append(teile, inline(strings.TrimSpace(z)))
		}
		out = append(out, "<p>"+strings.Join(teile, "<br>")+"</p>")
	}
	return strings.Join(out, "")
}

// Versandkosten für einen Artikel (Inland DE). Digitale Artikel: 0.
func Versandkosten(f *Feed, preis float64, digital bool) float64 {
	if digital || f == nil {
		return 0
	}
	v, err := Euro(f.Shipping["DE"])
	if err != nil {
		return 0
	}
	if grenze, err := Euro(f.FreeShippingFrom); err == nil && grenze > 0 && preis >= grenze {
		return 0
	}
	return v
}

// Optionen steuern das Aufbereiten.
type Optionen struct {
	Zuordnung map[string]string
	ShopName  string
	MaxBilder int // je Angebot (Standard 6)
}

// Aufbereiten macht aus dem Feed die Fundus-Einträge. Produkte ohne
// gültigen Preis werden übersprungen und gemeldet.
func Aufbereiten(f *Feed, o Optionen) ([]Eintrag, []string) {
	if o.MaxBilder <= 0 {
		o.MaxBilder = 6
	}
	shopName := o.ShopName
	if shopName == "" {
		shopName = f.Shop
	}
	var out []Eintrag
	var hinweise []string
	gesehen := map[string]bool{}
	for _, p := range f.Products {
		titel := strings.TrimSpace(p.Title)
		schl := strings.TrimSpace(p.Key)
		if schl == "" && p.ID != 0 {
			schl = strconv.Itoa(p.ID)
		}
		if titel == "" || schl == "" {
			hinweise = append(hinweise, fmt.Sprintf("Produkt ohne Titel/ID übersprungen (%s)", p.Slug))
			continue
		}
		if gesehen[schl] { // dasselbe Produkt zweimal in der Quelle
			continue
		}
		grund, err := Euro(p.Price)
		if err != nil {
			hinweise = append(hinweise, fmt.Sprintf("„%s“: kein gültiger Preis", titel))
			continue
		}
		streich, _ := Euro(p.ComparePrice)
		bilder := absolut(p.Images, p.URL, f.URL)
		if len(bilder) > o.MaxBilder {
			bilder = bilder[:o.MaxBilder]
		}
		kat := Kategorie(p.Category, o.Zuordnung)
		stich := []string{}
		if c := strings.TrimSpace(p.Category); c != "" {
			stich = append(stich, c)
		}
		if shopName != "" {
			stich = append(stich, shopName)
		}
		basis := Eintrag{
			ShopKategorie: p.Category, Kategorie: kat, Bilder: bilder, URL: p.URL,
			Digital: p.Digital, Stichworte: stich,
		}
		text := TextZuHTML(p.Description)
		if len(p.Variants) == 0 {
			e := basis
			e.Schluessel = schl
			e.Titel = kuerzen(titel, 120)
			e.Beschreibung = text
			e.Preis = grund
			if streich > grund {
				e.Streichpreis = streich
			}
			e.Bestand = bestand(p.Stock, p.InStock)
			e.Versand = Versandkosten(f, e.Preis, e.Digital)
			out = append(out, e)
			gesehen[e.Schluessel] = true
			continue
		}
		// R961: ein Angebot mit Ausführungen statt je Variante eines.
		e := basis
		e.Schluessel = schl
		e.Titel = kuerzen(titel, 120)
		e.Beschreibung = text
		namen := map[string]bool{}
		billig, billigFrei := math.Inf(1), math.Inf(1)
		summe, unbegrenzt := 0, false
		for _, v := range p.Variants {
			name := strings.Join(strings.Fields(v.Name), " ")
			if name == "" || namen[strings.ToLower(name)] {
				continue
			}
			namen[strings.ToLower(name)] = true
			preis := grund
			if v.Price != "" {
				if vp, err := Euro(v.Price); err == nil {
					preis = vp
				}
			}
			if preis <= 0 {
				continue
			}
			b := bestand(v.Stock, v.InStock)
			frei := b != 0
			if b < 0 {
				unbegrenzt = true
			} else {
				summe += b
			}
			e.Varianten = append(e.Varianten, Ausfuehrung{Name: kuerzen(name, 80), Preis: preis, Verfuegbar: frei})
			billig = math.Min(billig, preis)
			if frei {
				billigFrei = math.Min(billigFrei, preis)
			}
		}
		if len(e.Varianten) == 0 {
			hinweise = append(hinweise, fmt.Sprintf("„%s“: Varianten ohne Namen/Preis", titel))
			continue
		}
		e.Preis = billigFrei
		if math.IsInf(e.Preis, 1) {
			e.Preis = billig
		}
		if len(e.Varianten) == 1 { // nur eine Ausführung: keine Auswahl nötig
			e.Titel = kuerzen(titel+" – "+e.Varianten[0].Name, 120)
			e.Varianten = nil
		}
		if streich > e.Preis {
			e.Streichpreis = streich
		}
		e.Bestand = summe
		if unbegrenzt {
			e.Bestand = -1
		}
		e.Versand = Versandkosten(f, e.Preis, e.Digital)
		out = append(out, e)
		gesehen[e.Schluessel] = true
	}
	return out, hinweise
}

func bestand(stock *int, inStock bool) int {
	if stock != nil {
		if *stock < 0 {
			return 0
		}
		return *stock
	}
	if !inStock {
		return 0
	}
	return -1
}

func kuerzen(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// absolut macht relative Bild-Adressen absolut (Basis: Produktseite, dann
// Shop-Adresse) und verwirft alles außer http(s).
func absolut(bilder []string, basen ...string) []string {
	var basis *url.URL
	for _, b := range basen {
		if u, err := url.Parse(b); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			basis = u
			break
		}
	}
	var out []string
	for _, b := range bilder {
		u, err := url.Parse(strings.TrimSpace(b))
		if err != nil {
			continue
		}
		if !u.IsAbs() {
			if basis == nil {
				continue
			}
			u = basis.ResolveReference(u)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			continue
		}
		out = append(out, u.String())
	}
	return out
}

// Fingerabdruck über alles, was im Angebot landet – außer dem Bestand (der
// wird getrennt geführt, damit Verkäufe in Fundus nicht bei jedem Abgleich
// überschrieben werden).
func (e Eintrag) Fingerabdruck(extra ...string) string {
	h := sha256.New()
	teile := []string{e.Schluessel, e.Titel, e.Beschreibung, e.Kategorie, e.URL,
		strconv.FormatFloat(e.Preis, 'f', 2, 64), strconv.FormatFloat(e.Streichpreis, 'f', 2, 64),
		strconv.FormatFloat(e.Versand, 'f', 2, 64), strings.Join(e.Bilder, "\x1f"),
		strings.Join(e.Stichworte, "\x1f"), strconv.FormatBool(e.Digital)}
	for _, v := range e.Varianten {
		teile = append(teile, v.Name, strconv.FormatFloat(v.Preis, 'f', 2, 64), strconv.FormatBool(v.Verfuegbar))
	}
	teile = append(teile, extra...)
	for _, t := range teile {
		h.Write([]byte(t))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}
