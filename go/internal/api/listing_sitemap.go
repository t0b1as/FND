package api

// Angebotsliste für Suchmaschinen (R959): Die Lua-Oberfläche baut daraus
// /sitemap.xml und die vorab gerenderte Liste auf /listings. Nur öffentliche
// Angaben (wie GET /api/v1/listings), ohne Bilder und Beschreibung.

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/fundus/node/internal/storage"
)

// GET /api/v1/listings/sitemap?limit=N
func (s *Server) listingsSitemap(c *gin.Context) {
	limit := 5000
	if n, err := strconv.Atoi(c.Query("limit")); err == nil && n > 0 && n < limit {
		limit = n
	}
	type eintrag struct {
		ID        string  `json:"id"`
		Titel     string  `json:"title"`
		Preis     float64 `json:"price"`
		Kategorie string  `json:"category"`
		Stand     string  `json:"updated"`
		Shop      bool    `json:"shop,omitempty"`
		zeit      time.Time
	}
	out := []eintrag{}
	if s.store != nil {
		if recs, err := s.store.List(storage.RecordListing); err == nil {
			for _, r := range recs {
				if r == nil || r.DeletedAt != nil || r.Data == nil {
					continue
				}
				if sold, _ := r.Data["sold"].(bool); sold {
					continue
				}
				titel := strings.TrimSpace(getStr(r.Data, "title"))
				if titel == "" {
					continue
				}
				preis, _ := r.Data["price_min"].(float64)
				stand := r.UpdatedAt
				if stand.IsZero() {
					stand = r.CreatedAt
				}
				shop, _ := r.Data["shop_canonical"].(bool) // Original liegt im Webshop
				out = append(out, eintrag{ID: r.ID, Titel: titel, Preis: preis,
					Kategorie: getStr(r.Data, "category"), Stand: stand.UTC().Format("2006-01-02"),
					Shop: shop, zeit: stand})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].zeit.After(out[j].zeit) })
	if len(out) > limit {
		out = out[:limit]
	}
	c.Header("Cache-Control", "public, max-age=600")
	c.JSON(http.StatusOK, gin.H{"angebote": out})
}
