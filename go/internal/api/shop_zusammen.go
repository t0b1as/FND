package api

// Shop-Angebote zusammenführen (R961).
//
// Bis R960 legte der Import je Variante eines Produkts ein eigenes Angebot an
// (shop_key "<Produkt>:<Variante>"); fiel der Node mitten im Import aus, kam
// beim nächsten Lauf alles noch einmal dazu. Hier wird aufgeräumt – allein aus
// den vorhandenen Angeboten, die Quelle (der alte Shop) wird nicht gebraucht:
//
//   - Angebote mit demselben shop_key: das älteste bleibt, die übrigen gehen.
//   - Angebote desselben Produkts: Das älteste wird DAS Angebot und bekommt die
//     anderen als Ausführungen (Name, Preis, erhältlich); deren Bestand wird
//     addiert; die übrigen Angebote werden gelöscht (signierter Tombstone).
//   - Ein Angebot, über das schon verkauft wurde, wird nicht gelöscht, sondern
//     aus dem Verkauf genommen – die Käufe verweisen darauf.
//
// Die Bilder bleiben im FileStore: Alle Angebote eines Produkts teilen sie.

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/fundus/node/internal/storage"
)

type shopZusammenErgebnis struct {
	Zusammen int      `json:"zusammen"` // Produkte, deren Angebote vereint wurden
	Entfernt int      `json:"entfernt"` // gelöschte bzw. stillgelegte Angebote
	Hinweise []string `json:"hinweise,omitempty"`
}

var shopAusfuehrungAbsatz = regexp.MustCompile(`^\s*<p><b>Ausführung:</b>[^<]*</p>`)

// shopSchluesselTeilen: "<Produkt>:<Variante>" → beide Teile. Produkt-Schlüssel
// (Nummer oder urlId) enthalten keinen Doppelpunkt.
func shopSchluesselTeilen(k string) (produkt, variante string) {
	if i := strings.Index(k, ":"); i > 0 {
		return k[:i], strings.TrimSpace(k[i+1:])
	}
	return k, ""
}

// shopEigeneAngebote: eigene, nicht gelöschte Angebote aus dem Shop-Import,
// nach shop_key; je Schlüssel das älteste zuerst.
func (s *Server) shopEigeneAngebote() map[string][]*storage.Record {
	out := map[string][]*storage.Record{}
	if s.store == nil {
		return out
	}
	recs, err := s.store.List(storage.RecordListing)
	if err != nil {
		return out
	}
	me := s.nodeID()
	for _, r := range recs {
		if r == nil || r.DeletedAt != nil || r.Data == nil || r.OwnerID != me {
			continue
		}
		if k, _ := r.Data["shop_key"].(string); k != "" {
			out[k] = append(out[k], r)
		}
	}
	for _, l := range out {
		sort.Slice(l, func(i, j int) bool {
			if !l[i].CreatedAt.Equal(l[j].CreatedAt) {
				return l[i].CreatedAt.Before(l[j].CreatedAt)
			}
			return l[i].ID < l[j].ID
		})
	}
	return out
}

// shopHatVerkaeufe: Wurde über dieses Angebot schon verkauft?
func (s *Server) shopHatVerkaeufe(r *storage.Record) bool {
	if len(appliedTxs(r.Data)) > 0 || s.unappliedPurchases(r.ID, r.Data) > 0 {
		return true
	}
	n, ok := toFloatOK(r.Data["sold_count"])
	return ok && n > 0
}

func (s *Server) shopFrei(r *storage.Record) int {
	if v, _ := r.Data["sold"].(bool); v {
		return 0
	}
	q, verk := s.listingStock(r.ID, r.Data)
	if q-verk < 0 {
		return 0
	}
	return q - verk
}

// shopZusammenfuehren räumt auf und führt die Ablage (eintraege) nach.
func (s *Server) shopZusammenfuehren(ctx context.Context, eintraege map[string]*shopSpiegelEintrag) shopZusammenErgebnis {
	var erg shopZusammenErgebnis
	nachKey := s.shopEigeneAngebote()
	if len(nachKey) == 0 {
		return erg
	}
	// Produkt → Schlüssel (sortiert: erst der ohne Variante, dann nach Alter)
	produkte := map[string][]string{}
	for k := range nachKey {
		p, _ := shopSchluesselTeilen(k)
		produkte[p] = append(produkte[p], k)
	}
	weg := func(r *storage.Record) {
		if s.shopHatVerkaeufe(r) {
			// stilllegen statt löschen: Käufe verweisen auf dieses Angebot
			if err := s.shopSpiegelAendern(ctx, r, map[string]any{"quantity": float64(0), "sold": true, "shop_key": nil, "shop_alt": true}); err != nil {
				erg.Hinweise = append(erg.Hinweise, fmt.Sprint(r.Data["title"])+": stilllegen – "+err.Error())
				return
			}
		} else if err := s.shopSpiegelLoeschenMit(r, false); err != nil {
			erg.Hinweise = append(erg.Hinweise, fmt.Sprint(r.Data["title"])+": löschen – "+err.Error())
			return
		}
		erg.Entfernt++
	}
	for prod, keys := range produkte {
		if ctx.Err() != nil {
			break
		}
		sort.Slice(keys, func(i, j int) bool {
			_, vi := shopSchluesselTeilen(keys[i])
			_, vj := shopSchluesselTeilen(keys[j])
			if (vi == "") != (vj == "") {
				return vi == ""
			}
			a, b := nachKey[keys[i]][0], nachKey[keys[j]][0]
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.Before(b.CreatedAt)
			}
			return a.ID < b.ID
		})
		// 1. gleiche Schlüssel mehrfach: das älteste bleibt
		for _, k := range keys {
			for _, r := range nachKey[k][1:] {
				weg(r)
			}
		}
		_, ersteVar := shopSchluesselTeilen(keys[0])
		if len(keys) == 1 && ersteVar == "" {
			shopAblageNachfuehren(eintraege, prod, keys, nachKey[keys[0]][0], false)
			continue // schon ein Angebot je Produkt
		}
		// 2. ein Angebot je Produkt
		bleibt := nachKey[keys[0]][0]
		ausf := variantenLesen(bleibt.Data) // falls schon zusammengeführt
		namen := map[string]bool{}
		for _, v := range ausf {
			namen[strings.ToLower(v.Name)] = true
		}
		frei := s.shopFrei(bleibt)
		titel, _ := bleibt.Data["title"].(string)
		text, _ := bleibt.Data["description"].(string)
		var eigene []string // Variantennamen, die als Stichwort am Angebot hingen
		for i, k := range keys {
			_, name := shopSchluesselTeilen(k)
			r := nachKey[k][0]
			if i > 0 {
				frei += s.shopFrei(r)
			}
			if name == "" {
				continue
			}
			eigene = append(eigene, name)
			if i == 0 {
				titel = strings.TrimSuffix(titel, " – "+name)
				text = shopAusfuehrungAbsatz.ReplaceAllString(text, "")
			}
			if len([]rune(name)) > variantenNameMax {
				name = string([]rune(name)[:variantenNameMax])
			}
			name = strings.NewReplacer("<", "", ">", "", "|", "/").Replace(strings.Join(strings.Fields(name), " "))
			preis, _ := toFloatOK(r.Data["price_min"])
			if name == "" || namen[strings.ToLower(name)] || preis <= 0 {
				continue
			}
			namen[strings.ToLower(name)] = true
			ausf = append(ausf, listingVariante{Name: name, Preis: rund2(preis), Aus: s.shopFrei(r) <= 0})
		}
		body := map[string]any{"shop_key": prod, "quantity": float64(frei), "sold": frei <= 0}
		if len(ausf) >= 2 {
			if len(ausf) > variantenMax {
				erg.Hinweise = append(erg.Hinweise, fmt.Sprintf("„%s“: mehr als %d Ausführungen – nicht zusammengeführt", titel, variantenMax))
				continue
			}
			vl := make([]any, 0, len(ausf))
			for _, v := range ausf {
				m := map[string]any{"name": v.Name, "price": v.Preis}
				if v.Aus {
					m["aus"] = true
				}
				vl = append(vl, m)
			}
			body["variants"], body["title"], body["description"] = vl, titel, text
			// Variantennamen nicht als Stichworte des ganzen Produkts führen
			if kw, ok := bleibt.Data["keywords"].([]any); ok {
				var neu []any
				for _, x := range kw {
					t, _ := x.(string)
					drin := false
					for _, e := range eigene {
						drin = drin || strings.EqualFold(e, t)
					}
					if !drin {
						neu = append(neu, x)
					}
				}
				body["keywords"] = neu
			}
		}
		if err := s.shopSpiegelAendern(ctx, bleibt, body); err != nil {
			erg.Hinweise = append(erg.Hinweise, titel+": zusammenführen – "+err.Error())
			continue
		}
		for _, k := range keys[1:] {
			weg(nachKey[k][0])
		}
		if len(keys) > 1 {
			erg.Zusammen++
		}
		shopAblageNachfuehren(eintraege, prod, keys, bleibt, true)
	}
	if erg.Zusammen+erg.Entfernt > 0 && s.log != nil {
		s.log.Info("Shop-Angebote zusammengeführt (R961)", zap.Int("produkte", erg.Zusammen), zap.Int("entfernt", erg.Entfernt))
	}
	return erg
}

// shopAblageNachfuehren: Die Ablage kennt danach genau einen Eintrag je
// Produkt, mit den schon geladenen Bildern aller früheren Einträge.
func shopAblageNachfuehren(eintraege map[string]*shopSpiegelEintrag, prod string, keys []string, bleibt *storage.Record, geaendert bool) {
	if eintraege == nil {
		return
	}
	neu := eintraege[prod]
	if neu == nil {
		neu = &shopSpiegelEintrag{Bestand: -2}
		geaendert = true
	}
	if neu.Bilder == nil {
		neu.Bilder = map[string]string{}
	}
	if neu.Vorschau == nil {
		neu.Vorschau = map[string]string{}
	}
	for _, k := range keys {
		if alt := eintraege[k]; alt != nil && k != prod {
			for u, h := range alt.Bilder {
				neu.Bilder[u] = h
			}
			for h, v := range alt.Vorschau {
				neu.Vorschau[h] = v
			}
			delete(eintraege, k)
			geaendert = true
		}
	}
	if neu.ListingID != bleibt.ID {
		neu.ListingID, geaendert = bleibt.ID, true
	}
	if geaendert {
		neu.Fingerabdruck, neu.Bestand = "", -2 // beim nächsten Import frisch abgleichen
		neu.Titel, _ = bleibt.Data["title"].(string)
	}
	eintraege[prod] = neu
}

// shopOriginalNachziehen (R965): Importierte Angebote, die für Suchmaschinen
// auf den Webshop als Original zeigen (rel=canonical), stehen nicht in der
// Sitemap und werden von Google nicht aufgenommen. Ist die Einstellung
// abgeschaltet – oder gibt es den Shop nicht mehr (keine Feed-Adresse) –, muss
// das an den vorhandenen Angeboten nachgezogen werden; der Import selbst kommt
// ohne erreichbaren Shop nie dazu. Ohne Feed-Adresse verschwindet auch der
// Verweis „zur Produktseite“, er führte ins Leere.
func (s *Server) shopOriginalNachziehen(ctx context.Context, cfg shopSpiegelConfig) int {
	shopWeg := strings.TrimSpace(cfg.FeedURL) == ""
	if cfg.Canonical && !shopWeg {
		return 0
	}
	n := 0
	for _, l := range s.shopEigeneAngebote() {
		for _, r := range l {
			if ctx.Err() != nil {
				return n
			}
			body := map[string]any{}
			if k, _ := r.Data["shop_canonical"].(bool); k {
				body["shop_canonical"] = false
			}
			if _, hat := r.Data["shop_url"]; hat && shopWeg {
				body["shop_url"] = nil
			}
			if len(body) == 0 {
				continue
			}
			if err := s.shopSpiegelAendern(ctx, r, body); err == nil {
				n++
			}
		}
	}
	if n > 0 && s.log != nil {
		s.log.Info("Shop-Angebote: Verweis auf den Webshop als Original entfernt (R965)", zap.Int("angebote", n))
	}
	return n
}

// shopNurZusammenfuehren: aufräumen ohne Import (nach dem Start und per Knopf).
func (s *Server) shopNurZusammenfuehren() (shopZusammenErgebnis, bool) {
	if s.store == nil || !shopSpiegelLaeuft.CompareAndSwap(false, true) {
		return shopZusammenErgebnis{}, false
	}
	defer shopSpiegelLaeuft.Store(false)
	defer func() { _ = recover() }()
	shopSpiegelMu.Lock()
	d := s.shopSpiegelLesen()
	shopSpiegelMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s.shopOriginalNachziehen(ctx, d.Config)
	erg := s.shopZusammenfuehren(ctx, d.Eintraege)
	if erg.Zusammen+erg.Entfernt > 0 || len(erg.Hinweise) > 0 {
		shopSpiegelMu.Lock()
		akt := s.shopSpiegelLesen()
		akt.Eintraege = d.Eintraege
		akt.Lauf.Zusammen, akt.Lauf.Ende = erg.Zusammen, time.Now().Unix()
		akt.Lauf.Geloescht = erg.Entfernt
		akt.Lauf.Hinweise = erg.Hinweise
		_ = s.shopSpiegelSchreiben(akt)
		shopSpiegelMu.Unlock()
	}
	return erg, true
}

// POST /api/v1/admin/shopspiegel/zusammen
func (s *Server) shopZusammenJetzt(c *gin.Context) {
	erg, ok := s.shopNurZusammenfuehren()
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"error": "Gerade läuft ein Abgleich – bitte gleich noch einmal."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "zusammen": erg.Zusammen, "entfernt": erg.Entfernt, "hinweise": erg.Hinweise})
}
