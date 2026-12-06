package api

// Ausführungen eines Angebots (R961).
//
// Ein Produkt, das es in mehreren Ausführungen gibt (Farbe, Größe, Länge …),
// ist EIN Angebot mit einer Auswahl – nicht je Ausführung ein eigenes. Der
// Shop-Import legte bisher je Ausführung ein Angebot an; der Marktplatz stand
// dadurch voller fast gleicher Einträge.
//
//	data["variants"] = [{"name": "Rot / L", "price": 12.9, "aus": false}, …]
//
//   - Jede Ausführung hat ihren Preis; price_min/price_max des Angebots sind
//     der kleinste/größte Preis der erhältlichen Ausführungen (Listen zeigen
//     „ab …“).
//   - "aus" = diese Ausführung ist gerade nicht erhältlich.
//   - Der Bestand (quantity) gilt für das Angebot insgesamt.
//   - Beim Kauf nennt der Käufer die Ausführung; der Node rechnet mit deren
//     Preis (Escrow und PayPal) und vermerkt sie im Kauf.

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

type listingVariante struct {
	Name  string
	Preis float64
	Aus   bool
}

const (
	variantenMax     = 60
	variantenNameMax = 80
)

// variantenLesen liest die Ausführungen eines Angebots (nil = keine).
func variantenLesen(d map[string]any) []listingVariante {
	if d == nil {
		return nil
	}
	arr, ok := d["variants"].([]any)
	if !ok {
		if m, ok2 := d["variants"].([]map[string]any); ok2 {
			for _, x := range m {
				arr = append(arr, x)
			}
		}
	}
	var out []listingVariante
	for _, x := range arr {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		name = strings.TrimSpace(name)
		preis, pok := toFloatOK(m["price"])
		if name == "" || !pok || preis <= 0 {
			continue
		}
		aus, _ := m["aus"].(bool)
		out = append(out, listingVariante{Name: name, Preis: rund2(preis), Aus: aus})
	}
	return out
}

// variantenNorm prüft und vereinheitlicht body["variants"] (falls angegeben)
// und setzt daraus price/price_min/price_max. Eine leere Liste entfernt die
// Ausführungen wieder (der Preis bleibt, wie er im selben Aufruf gesetzt ist).
func variantenNorm(body map[string]any) error {
	roh, da := body["variants"]
	if !da {
		return nil
	}
	if roh == nil {
		body["variants"] = []any{}
		return nil
	}
	arr, ok := roh.([]any)
	if !ok {
		return errors.New("Ausführungen: Liste erwartet")
	}
	if len(arr) > variantenMax {
		return fmt.Errorf("höchstens %d Ausführungen", variantenMax)
	}
	gesehen := map[string]bool{}
	out := make([]any, 0, len(arr))
	min, max := math.Inf(1), 0.0
	minAlle, maxAlle := math.Inf(1), 0.0
	for _, x := range arr {
		m, ok := x.(map[string]any)
		if !ok {
			return errors.New("Ausführungen: ungültiger Eintrag")
		}
		name, _ := m["name"].(string)
		name = strings.Join(strings.Fields(name), " ")
		if name == "" || len([]rune(name)) > variantenNameMax || strings.ContainsAny(name, "<>|") {
			return fmt.Errorf("Ausführung „%s“: Name fehlt, ist länger als %d Zeichen oder enthält < > |", kiKuerzen(name, 30), variantenNameMax)
		}
		if gesehen[strings.ToLower(name)] {
			return fmt.Errorf("Ausführung „%s“ steht doppelt in der Liste", name)
		}
		gesehen[strings.ToLower(name)] = true
		preis, pok := toFloatOK(m["price"])
		preis = rund2(preis)
		if !pok || preis <= 0 || preis > 1e9 {
			return fmt.Errorf("Ausführung „%s“: Preis fehlt", name)
		}
		aus, _ := m["aus"].(bool)
		e := map[string]any{"name": name, "price": preis}
		if aus {
			e["aus"] = true
		} else {
			min, max = math.Min(min, preis), math.Max(max, preis)
		}
		minAlle, maxAlle = math.Min(minAlle, preis), math.Max(maxAlle, preis)
		out = append(out, e)
	}
	body["variants"] = out
	if len(out) == 0 {
		return nil
	}
	if max == 0 { // alles gerade nicht erhältlich: Preise trotzdem zeigen
		min, max = minAlle, maxAlle
	}
	body["price"], body["price_min"], body["price_max"] = min, min, max
	return nil
}

// variantePreis: Preis der gewählten Ausführung. hat=false → das Angebot hat
// keine Ausführungen (dann gilt sein normaler Preis).
func variantePreis(d map[string]any, name string) (preis float64, hat bool, err error) {
	vs := variantenLesen(d)
	if len(vs) == 0 {
		return 0, false, nil
	}
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return 0, true, errors.New("Bitte eine Ausführung wählen.")
	}
	for _, v := range vs {
		if strings.EqualFold(v.Name, name) {
			if v.Aus {
				return 0, true, fmt.Errorf("Die Ausführung „%s“ ist gerade nicht erhältlich.", v.Name)
			}
			return v.Preis, true, nil
		}
	}
	return 0, true, fmt.Errorf("Die Ausführung „%s“ gibt es bei diesem Angebot nicht (mehr).", kiKuerzen(name, 40))
}

// variantenAnwenden: nach dem Zusammenstellen eines Angebots – Preisfelder aus
// den Ausführungen ableiten. Eine leere Liste entfernt das Feld. Ungültige
// Listen werden hier verworfen; die Handler prüfen vorher mit variantenNorm
// und melden den Fehler.
func variantenAnwenden(d map[string]any) {
	if d == nil {
		return
	}
	if _, da := d["variants"]; !da {
		return
	}
	tmp := map[string]any{"variants": d["variants"]}
	if err := variantenNorm(tmp); err != nil {
		delete(d, "variants")
		return
	}
	if l, _ := tmp["variants"].([]any); len(l) == 0 {
		delete(d, "variants")
		return
	}
	for _, k := range []string{"variants", "price", "price_min", "price_max"} {
		d[k] = tmp[k]
	}
}
