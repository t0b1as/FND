package shopspiegel

// Squarespace als Quelle (R959): Einmaliger Import aus einem Squarespace-
// Shop, ohne eigenen Feed. Gelesen wird das JSON, das Squarespace für jede
// Seite liefert (Anhang ?format=json):
//
//   /shop?format=json         → Produktliste (items[], pagination)
//   /shop/p/<id>?format=json  → ein Produkt (item mit Varianten, Bildern, Text)
//
// Fällt das JSON aus, dient die normale Produktseite als Rückfall (Meta-Tags
// og:title/og:image/product:price:amount und das data-variants-Attribut).

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// SquarespaceListe liest eine Seite der Produktliste.
func SquarespaceListe(daten []byte) (pfade []string, naechste string, err error) {
	var d struct {
		Items []struct {
			URLID   string `json:"urlId"`
			FullURL string `json:"fullUrl"`
		} `json:"items"`
		Pagination struct {
			NextPage    bool   `json:"nextPage"`
			NextPageURL string `json:"nextPageUrl"`
		} `json:"pagination"`
	}
	if err := json.Unmarshal(daten, &d); err != nil {
		return nil, "", fmt.Errorf("Squarespace-Liste nicht lesbar: %w", err)
	}
	if d.Items == nil {
		return nil, "", errors.New("keine Squarespace-Produktliste (items fehlt)")
	}
	for _, it := range d.Items {
		switch {
		case it.FullURL != "":
			pfade = append(pfade, it.FullURL)
		case it.URLID != "":
			pfade = append(pfade, "p/"+it.URLID) // relativ zur Shop-Seite
		}
	}
	if d.Pagination.NextPage {
		naechste = d.Pagination.NextPageURL
	}
	return pfade, naechste, nil
}

// IstSquarespaceListe: hat das JSON die Form einer Squarespace-Sammlung?
func IstSquarespaceListe(daten []byte) bool {
	var d map[string]json.RawMessage
	if json.Unmarshal(daten, &d) != nil {
		return false
	}
	_, items := d["items"]
	_, coll := d["collection"]
	_, products := d["products"]
	return items && (coll || !products)
}

type sqVariante struct {
	Attributes   map[string]any `json:"attributes"`
	OptionValues []struct {
		OptionName string `json:"optionName"`
		Value      string `json:"value"`
	} `json:"optionValues"`
	Price          any   `json:"price"`
	SalePrice      any   `json:"salePrice"`
	PriceMoney     any   `json:"priceMoney"`
	SalePriceMoney any   `json:"salePriceMoney"`
	OnSale         bool  `json:"onSale"`
	Unlimited      *bool `json:"unlimited"`
	QtyInStock     *int  `json:"qtyInStock"`
	Stock          *struct {
		Quantity  *int  `json:"quantity"`
		Unlimited *bool `json:"unlimited"`
	} `json:"stock"`
}

type sqItem struct {
	ID         string   `json:"id"`
	URLID      string   `json:"urlId"`
	FullURL    string   `json:"fullUrl"`
	Title      string   `json:"title"`
	Body       string   `json:"body"`
	Excerpt    string   `json:"excerpt"`
	Categories []string `json:"categories"`
	AssetURL   string   `json:"assetUrl"`
	Items      []struct {
		AssetURL string `json:"assetUrl"`
	} `json:"items"`
	ProductType           int          `json:"productType"`
	Variants              []sqVariante `json:"variants"`
	VariantOptionOrdering []string     `json:"variantOptionOrdering"`
	StructuredContent     *struct {
		ProductType           int          `json:"productType"`
		Variants              []sqVariante `json:"variants"`
		VariantOptionOrdering []string     `json:"variantOptionOrdering"`
	} `json:"structuredContent"`
}

// geld liest einen Squarespace-Preis: Cent-Zahl (alt) oder
// {"value":"9.99"} / {"decimalValue":"9.99"} (neu). ok=false, wenn leer.
func geld(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if x <= 0 {
			return 0, false
		}
		return math.Round(x) / 100, true
	case map[string]any:
		for _, k := range []string{"value", "decimalValue"} {
			if s, ok := x[k].(string); ok && s != "" {
				if f, err := Euro(s); err == nil && f > 0 {
					return f, true
				}
			}
			if f, ok := x[k].(float64); ok && f > 0 {
				return math.Round(f*100) / 100, true
			}
		}
	case string:
		if f, err := Euro(x); err == nil && f > 0 {
			return f, true
		}
	}
	return 0, false
}

func (v sqVariante) name(ordnung []string) string {
	if len(v.OptionValues) > 0 {
		var t []string
		for _, o := range v.OptionValues {
			if s := strings.TrimSpace(o.Value); s != "" {
				t = append(t, s)
			}
		}
		return strings.Join(t, " / ")
	}
	keys := ordnung
	if len(keys) == 0 {
		for k := range v.Attributes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
	}
	var t []string
	for _, k := range keys {
		if val, ok := v.Attributes[k]; ok {
			if s := strings.TrimSpace(fmt.Sprint(val)); s != "" {
				t = append(t, s)
			}
		}
	}
	return strings.Join(t, " / ")
}

// preise: (Verkaufspreis, Streichpreis)
func (v sqVariante) preise() (float64, float64, bool) {
	normal, ok := geld(v.PriceMoney)
	if !ok {
		normal, ok = geld(v.Price)
	}
	if !ok {
		return 0, 0, false
	}
	if v.OnSale {
		sale, sok := geld(v.SalePriceMoney)
		if !sok {
			sale, sok = geld(v.SalePrice)
		}
		if sok && sale < normal {
			return sale, normal, true
		}
	}
	return normal, 0, true
}

func (v sqVariante) bestand() *int {
	if v.Stock != nil {
		if v.Stock.Unlimited != nil && *v.Stock.Unlimited {
			return nil
		}
		if v.Stock.Quantity != nil {
			q := *v.Stock.Quantity
			return &q
		}
	}
	if v.Unlimited != nil && *v.Unlimited {
		return nil
	}
	if v.QtyInStock != nil && v.Unlimited != nil {
		q := *v.QtyInStock
		return &q
	}
	return nil
}

func bildURL(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "//") {
		u = "https:" + u
	}
	if !strings.Contains(u, "?") {
		u += "?format=1500w"
	}
	return u
}

// SquarespaceProdukt liest /shop/p/<id>?format=json. basis ist die
// Shop-Adresse (für die Produktseite).
func SquarespaceProdukt(daten []byte, basis string) (Produkt, error) {
	var d struct {
		Item *sqItem `json:"item"`
	}
	if err := json.Unmarshal(daten, &d); err != nil {
		return Produkt{}, fmt.Errorf("Produkt-JSON nicht lesbar: %w", err)
	}
	if d.Item == nil || strings.TrimSpace(d.Item.Title) == "" {
		return Produkt{}, errors.New("Produkt-JSON ohne item/title")
	}
	it := d.Item
	vs, ordnung, typ := it.Variants, it.VariantOptionOrdering, it.ProductType
	if it.StructuredContent != nil {
		if len(vs) == 0 {
			vs = it.StructuredContent.Variants
		}
		if len(ordnung) == 0 {
			ordnung = it.StructuredContent.VariantOptionOrdering
		}
		if typ == 0 {
			typ = it.StructuredContent.ProductType
		}
	}
	p := Produkt{
		Key:      firstNonEmpty(it.URLID, it.ID),
		Title:    strings.TrimSpace(html.UnescapeString(it.Title)),
		Category: "",
		Digital:  typ == 2,
		InStock:  true,
		Currency: "EUR",
	}
	if len(it.Categories) > 0 {
		p.Category = strings.TrimSpace(it.Categories[0])
	}
	if b, err := url.Parse(basis); err == nil && it.FullURL != "" {
		if r, err := b.Parse(it.FullURL); err == nil {
			p.URL = r.String()
		}
	}
	text := HTMLZuText(it.Body)
	if t := HTMLZuText(it.Excerpt); len([]rune(text)) < 20 || len(text) > 20000 {
		if t != "" {
			text = t
		}
	}
	p.Description = text
	for _, im := range it.Items {
		if u := bildURL(im.AssetURL); u != "" {
			p.Images = append(p.Images, u)
		}
	}
	if len(p.Images) == 0 {
		if u := bildURL(it.AssetURL); u != "" {
			p.Images = append(p.Images, u)
		}
	}
	return mitVarianten(p, vs, ordnung)
}

func mitVarianten(p Produkt, vs []sqVariante, ordnung []string) (Produkt, error) {
	type vv struct {
		name           string
		preis, streich float64
		stock          *int
	}
	var liste []vv
	for _, v := range vs {
		pr, st, ok := v.preise()
		if !ok {
			continue
		}
		liste = append(liste, vv{v.name(ordnung), pr, st, v.bestand()})
	}
	if len(liste) == 0 {
		return p, errors.New("„" + p.Title + "“: kein Preis gefunden")
	}
	billig := 0
	for i, v := range liste {
		if v.preis < liste[billig].preis {
			billig = i
		}
	}
	p.Price = fmt.Sprintf("%.2f", liste[billig].preis)
	if liste[billig].streich > 0 {
		p.ComparePrice = fmt.Sprintf("%.2f", liste[billig].streich)
	}
	if len(liste) == 1 || liste[0].name == "" {
		p.Stock = liste[0].stock
		p.InStock = p.Stock == nil || *p.Stock > 0
		return p, nil
	}
	alleWeg := true
	for _, v := range liste {
		if v.name == "" {
			continue
		}
		p.Variants = append(p.Variants, Variante{Name: v.name, Price: fmt.Sprintf("%.2f", v.preis),
			InStock: v.stock == nil || *v.stock > 0, Stock: v.stock})
		if v.stock == nil || *v.stock > 0 {
			alleWeg = false
		}
	}
	p.InStock = !alleWeg
	return p, nil
}

var (
	metaTag     = regexp.MustCompile(`(?is)<meta\s[^>]*>`)
	metaAttr    = regexp.MustCompile(`(?is)([a-z][a-z0-9:_-]*)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	datenVarRe  = regexp.MustCompile(`(?is)data-variants\s*=\s*"([^"]*)"`)
	galerieBild = regexp.MustCompile(`(?is)data-(?:image|src)\s*=\s*"(https?://images\.squarespace-cdn\.com/[^"]+)"`)
	produktText = regexp.MustCompile(`(?is)<div[^>]*class="[^"]*product-description[^"]*"[^>]*>(.*?)</div>\s*</div>`)
)

// SquarespaceHTML: Rückfall aus der normalen Produktseite.
func SquarespaceHTML(seite []byte, adresse string) (Produkt, error) {
	m := map[string]string{}
	for _, tag := range metaTag.FindAll(seite, 400) {
		a := map[string]string{}
		for _, x := range metaAttr.FindAllSubmatch(tag, -1) {
			v := string(x[2])
			if v == "" {
				v = string(x[3])
			}
			a[strings.ToLower(string(x[1]))] = html.UnescapeString(v)
		}
		k := a["property"]
		if k == "" {
			k = a["name"]
		}
		if k != "" && a["content"] != "" {
			if _, da := m[k]; !da {
				m[k] = a["content"]
			}
		}
	}
	p := Produkt{Title: strings.TrimSpace(m["og:title"]), URL: adresse, InStock: true, Currency: "EUR"}
	if p.Title == "" {
		return p, errors.New("Produktseite ohne og:title")
	}
	if u, err := url.Parse(adresse); err == nil {
		teile := strings.Split(strings.Trim(u.Path, "/"), "/")
		p.Key = teile[len(teile)-1]
	}
	if i := strings.Index(p.Title, " — "); i > 0 { // „Titel — Seitenname“
		p.Title = strings.TrimSpace(p.Title[:i])
	}
	p.Description = m["og:description"]
	if t := produktText.FindSubmatch(seite); t != nil {
		if s := HTMLZuText(string(t[1])); len(s) > len(p.Description) {
			p.Description = s
		}
	}
	gesehen := map[string]bool{}
	for _, g := range galerieBild.FindAllSubmatch(seite, 40) {
		u := bildURL(strings.SplitN(string(g[1]), "?", 2)[0])
		if !gesehen[u] {
			gesehen[u] = true
			p.Images = append(p.Images, u)
		}
	}
	if len(p.Images) == 0 && m["og:image"] != "" {
		p.Images = []string{strings.Replace(m["og:image"], "http://", "https://", 1)}
	}
	if strings.Contains(strings.ToLower(m["product:availability"]), "out") {
		p.InStock = false
	}
	if dv := datenVarRe.FindSubmatch(seite); dv != nil {
		var vs []sqVariante
		if json.Unmarshal([]byte(html.UnescapeString(string(dv[1]))), &vs) == nil && len(vs) > 0 {
			return mitVarianten(p, vs, nil)
		}
	}
	preis, err := Euro(m["product:price:amount"])
	if err != nil || preis <= 0 {
		return p, errors.New("„" + p.Title + "“: kein Preis auf der Produktseite")
	}
	p.Price = fmt.Sprintf("%.2f", preis)
	if !p.InStock {
		null := 0
		p.Stock = &null
	}
	return p, nil
}

var (
	skriptRe = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	liRe     = regexp.MustCompile(`(?i)<li[^>]*>`)
	brRe     = regexp.MustCompile(`(?i)<br\s*/?>`)
	blockRe  = regexp.MustCompile(`(?i)</(p|div|h[1-6]|ul|ol|blockquote)>`)
	hRe      = regexp.MustCompile(`(?i)<h[1-6][^>]*>`)
	fettRe   = regexp.MustCompile(`(?is)<(strong|b)\b[^>]*>(.*?)</(strong|b)>`)
	tagRe    = regexp.MustCompile(`(?s)<[^>]+>`)
	leerRe   = regexp.MustCompile(`[ \t]+`)
	zeileRe  = regexp.MustCompile(`\n[ \t]+`)
	vielRe   = regexp.MustCompile(`\n{3,}`)
)

// HTMLZuText macht aus Squarespace-HTML das einfache Textformat, das
// TextZuHTML versteht (Absätze, „- “-Listen, „## “, **fett**).
func HTMLZuText(h string) string {
	if strings.TrimSpace(h) == "" {
		return ""
	}
	h = skriptRe.ReplaceAllString(h, "")
	h = liRe.ReplaceAllString(h, "\n- ")
	h = brRe.ReplaceAllString(h, "\n")
	h = blockRe.ReplaceAllString(h, "\n\n")
	h = hRe.ReplaceAllString(h, "\n\n## ")
	h = fettRe.ReplaceAllString(h, "**$2**")
	h = tagRe.ReplaceAllString(h, "")
	h = html.UnescapeString(h)
	h = strings.ReplaceAll(h, " ", " ")
	h = leerRe.ReplaceAllString(h, " ")
	h = zeileRe.ReplaceAllString(h, "\n")
	h = vielRe.ReplaceAllString(h, "\n\n")
	h = strings.ReplaceAll(h, "****", "")
	return strings.TrimSpace(h)
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}
