package api

import (
	"context"
	"time"

	"github.com/fundus/node/internal/p2p"
	"github.com/fundus/node/internal/storage"
	"go.uber.org/zap"
)

// standNachtragen unterschreibt den eigenen Bestand von vor R991 einmal neu –
// mit belegtem Änderungsdatum – und macht ihn bekannt. Danach lassen sich alte
// Fassungen dieser Einträge nicht mehr einspielen.
func (s *Server) standNachtragen(warten, abstand time.Duration) {
	if s.store == nil || s.node == nil {
		return
	}
	time.Sleep(warten)
	gesamt := 0
	for _, rt := range storage.PublicRecordTypes {
		listingStockMu.Lock() // nicht zugleich mit einem Verkauf
		neu, err := s.store.StandNachtragen(rt)
		listingStockMu.Unlock()
		if err != nil {
			continue
		}
		gesamt += len(neu)
		for _, r := range neu {
			if b, err := marshalRecord(r); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				_ = s.node.Publish(ctx, p2p.TopicListings, b)
				cancel()
			}
			time.Sleep(abstand)
		}
	}
	if gesamt > 0 && s.log != nil {
		s.log.Info("Eigener Bestand mit belegtem Datum neu unterschrieben", zap.Int("anzahl", gesamt))
	}
}
