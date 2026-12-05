package api

// Quantensichere Unterschriften auf der Chain (R957) – Schlüsselbund des Nodes.
//
// Die Regeln stehen in internal/chain/pq.go. Hier: Der Node hält zu jeder
// Wallet, die er signieren kann (angemeldete Nutzer, eigene Node-Wallet), den
// ML-DSA-Schlüssel bereit, hinterlegt ihn ab der Aktivierungshöhe selbsttätig
// auf der Chain und unterschreibt danach jede Transaktion dieser Wallet doppelt.
//
// Der ML-DSA-Seed kommt aus den Seed-Wörtern der Wallet, nie aus ihrem
// secp256k1-Schlüssel. Hinterlegte Wallets aus der Zeit vor R957 kennen nur
// den Schlüssel: Ist es die Wallet der Login-Wörter, zieht der Node den Seed
// im Hintergrund nach; ist es eine fremde, muss sie einmal neu hinterlegt
// werden (Wörter eingeben).

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/base64"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/fundus/node/internal/chain"
	"github.com/fundus/node/internal/identity"
	"github.com/fundus/node/internal/storage"
)

type pqEintrag struct {
	secp    *ecdsa.PrivateKey
	pq      *chain.PQPrivateKey
	pub     []byte
	pending int64 // Hinterlegung eingereicht (Unix)
	fehler  string
}

var (
	pqMu       sync.Mutex
	pqRing     = map[chain.Address]*pqEintrag{}
	pqNachMu   sync.Mutex // eine Nachzieh-Ableitung zur Zeit (256 MiB)
	pqNachDone = map[string]bool{}
	pqFremd    = map[string]bool{} // Fundus-ID → hinterlegte Wallet stammt nicht aus den Login-Wörtern
)

// pqEintragen nimmt eine Wallet in den Schlüsselbund auf.
func pqEintragen(secp *ecdsa.PrivateKey, seed []byte) {
	if secp == nil || secp.D == nil || len(seed) != 32 {
		return
	}
	addr := chain.PubkeyToAddress(&secp.PublicKey)
	pqMu.Lock()
	defer pqMu.Unlock()
	if e := pqRing[addr]; e != nil {
		return
	}
	k, err := chain.NewPQKey(seed)
	if err != nil {
		return
	}
	cp := *secp
	cp.D = new(big.Int).Set(secp.D)
	pqRing[addr] = &pqEintrag{secp: &cp, pq: k, pub: k.PublicKey().Bytes()}
}

// SetNodePQ: Node-Wallet in den Schlüsselbund (von main beim Start).
func SetNodePQ(secp *ecdsa.PrivateKey, seed []byte) { pqEintragen(secp, seed) }

// pqMerken: Wallet der Sitzung bereithalten (billig; bei jedem Sitzungszugriff).
func (s *Server) pqMerken(id *identity.Identity) {
	if id == nil || id.ChainAddr() == "" {
		return
	}
	a, ok := chain.AddressFromHex(id.ChainAddr())
	if !ok {
		return
	}
	pqMu.Lock()
	_, da := pqRing[a]
	pqMu.Unlock()
	if da {
		return
	}
	seed := id.PQSeed()
	if seed == nil {
		// Sitzung aus der Zeit vor R957: Ist KEINE Wallet hinterlegt, ist der
		// Sitzungsschlüssel die Wallet der Login-Wörter (walletOpen) – deren
		// Seed lässt sich sofort bilden. Hinterlegte Wallets zieht
		// pqLinkNachziehen nach.
		if len(id.SeedWords()) == 0 || s.linkedAddress(id) != "" {
			return
		}
		pq, err := identity.DerivePQSeed(id.SeedWords())
		k, kerr := id.ChainPrivateKey()
		if err != nil || kerr != nil {
			return
		}
		id.SetChainKeyPQ(k, pq)
		seed = pq
	}
	if k, err := id.ChainPrivateKey(); err == nil {
		pqEintragen(k, seed)
		k.D.SetInt64(0)
	}
}

// pqSigner ist chain.PQSigner: Schlüssel liefern, wenn er auf der Chain
// hinterlegt ist oder die Hinterlegung gerade unterwegs ist.
func (s *Server) pqSigner(addr chain.Address) *chain.PQPrivateKey {
	pqMu.Lock()
	e := pqRing[addr]
	pqMu.Unlock()
	if e == nil || s.chain == nil {
		return nil
	}
	if onchain := s.chain.PQKey(addr); onchain != nil {
		if bytes.Equal(onchain, e.pub) {
			return e.pq
		}
		return nil // anderer Schlüssel hinterlegt – diese Sitzung kann nicht unterschreiben
	}
	if e.pending != 0 && time.Now().Unix()-e.pending < 600 {
		return e.pq
	}
	return nil
}

// pqSchleife hinterlegt fehlende Schlüssel, sobald die Aktivierungshöhe erreicht ist.
func (s *Server) pqSchleife() {
	time.Sleep(45 * time.Second)
	for {
		s.pqHinterlegen()
		time.Sleep(30 * time.Second)
	}
}

func (s *Server) pqHinterlegen() {
	defer func() { _ = recover() }()
	if s.chain == nil || s.mempool == nil || s.chain.Height()+1 < chain.PQActivationHeight {
		return
	}
	wartend := map[chain.Address]bool{}
	for _, tx := range s.mempool.Pending() {
		wartend[tx.From] = true
	}
	pqMu.Lock()
	var offen []chain.Address
	for a, e := range pqRing {
		if e.pending == 0 || time.Now().Unix()-e.pending > 600 {
			offen = append(offen, a)
		}
	}
	pqMu.Unlock()
	for _, a := range offen {
		if s.chain.PQKey(a) != nil || wartend[a] {
			continue
		}
		balStr, nonce := s.chain.AccountInfo(a)
		bal, _ := new(big.Int).SetString(balStr, 10)
		stake := s.chain.StakeOf(a)
		if (bal == nil || bal.Sign() <= 0) && (stake == nil || stake.Sign() <= 0) && !chain.IsFoundingValidator(a) {
			continue // leeres Konto: nichts zu schützen, die Chain nähme es nicht an
		}
		pqMu.Lock()
		e := pqRing[a]
		pqMu.Unlock()
		tx, err := chain.BuildSignedPQKey(e.secp, e.pq, nil, nonce)
		if err == nil {
			err = s.mempool.Add(tx)
		}
		pqMu.Lock()
		if err != nil {
			e.fehler = err.Error()
		} else {
			e.pending, e.fehler = time.Now().Unix(), ""
		}
		pqMu.Unlock()
		if err != nil {
			if s.log != nil {
				s.log.Warn("ML-DSA-Schlüssel: Hinterlegung nicht eingereicht", zap.String("wallet", a.Hex()), zap.Error(err))
			}
			continue
		}
		s.broadcastTx(context.Background(), tx)
		_, _, _ = s.submitOrProduce(context.Background())
		if s.log != nil {
			s.log.Info("ML-DSA-Schlüssel zur Hinterlegung eingereicht (R957)", zap.String("wallet", a.Hex()))
		}
	}
}

// pqSeedAusAnfrage: ML-DSA-Seed zu den Wörtern einer Wallet-Anfrage
// (eigene Login-Wörter, wenn die Anfrage keine nennt).
func (s *Server) pqSeedAusAnfrage(sess *Session, req walletReq) []byte {
	words := req.Words
	if len(words) == 0 && req.Email == "" {
		if sess == nil || sess.identity == nil {
			return nil
		}
		words = sess.identity.SeedWords()
	} else if w, err := resolveSeed(req.Words, req.Email, req.Password); err == nil {
		words = w
	} else {
		return nil
	}
	seed, err := identity.DerivePQSeed(words)
	if err != nil {
		return nil
	}
	return seed
}

// pqLinkNachziehen: Hinterlegte Wallet ohne ML-DSA-Seed (vor R957). Stammt sie
// aus den Login-Wörtern (neue oder alte Ableitung), Seed ergänzen und die
// Hinterlegung neu schreiben. Sonst merken: muss neu hinterlegt werden.
func (s *Server) pqLinkNachziehen(id *identity.Identity) {
	defer func() { _ = recover() }()
	if id == nil || s.store == nil || len(id.SeedWords()) == 0 || id.ChainAddr() == "" {
		return
	}
	fid := strings.ToLower(id.FundusID)
	time.Sleep(20 * time.Second) // nicht mitten in die Anmeldung (256 MiB, ~10 s auf dem Pi)
	pqNachMu.Lock()
	defer pqNachMu.Unlock()
	if pqNachDone[fid] || id.PQSeed() != nil {
		return
	}
	pqNachDone[fid] = true
	ziel := strings.ToLower(id.ChainAddr())
	passt := false
	for _, ableiten := range []func([]string) (string, error){identity.DeriveAddressFromSeed, identity.DeriveNodeAddressFromSeed} {
		if a, err := ableiten(id.SeedWords()); err == nil && strings.ToLower(a) == ziel {
			passt = true
			break
		}
	}
	if !passt {
		pqMu.Lock()
		pqFremd[fid] = true
		pqMu.Unlock()
		// In der Hinterlegung vermerken – sonst liefe die teure Ableitung
		// nach jedem Neustart erneut.
		if rec, err := s.store.Get(storage.RecordWalletLink, walletLinkID(id.FundusID)); err == nil && rec != nil && rec.Data != nil {
			rec.Data["pq"] = "fremd"
			_ = s.store.Put(rec)
		}
		return
	}
	seed, err := identity.DerivePQSeed(id.SeedWords())
	k, kerr := id.ChainPrivateKey()
	if err != nil || kerr != nil {
		return
	}
	raw := append(crypto.FromECDSA(k), seed...)
	enc, err := identity.Encrypt(raw, id.LinkKey())
	for i := range raw {
		raw[i] = 0
	}
	if err == nil {
		_ = s.store.Put(&storage.Record{ID: walletLinkID(id.FundusID), Type: storage.RecordWalletLink,
			Data: map[string]any{"address": id.ChainAddr(), "enc": base64.StdEncoding.EncodeToString(enc)}})
	}
	id.SetChainKeyPQ(k, seed)
	s.pqMerken(id)
}

// GET /api/v1/chain/pq – Stand der Umstellung (und der eigenen Wallet).
func (s *Server) chainPQStatus(c *gin.Context) {
	if s.chain == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Chain nicht aktiv"})
		return
	}
	h := s.chain.Height()
	out := gin.H{"ab_block": chain.PQActivationHeight, "hoehe": h, "aktiv": h+1 >= chain.PQActivationHeight,
		"konten": s.chain.PQKeyCount(), "verfahren": "ML-DSA-65 zusätzlich zu secp256k1"}
	if sess := s.getSession(c); sess != nil && sess.identity != nil && sess.identity.ChainAddr() != "" {
		if a, ok := chain.AddressFromHex(sess.identity.ChainAddr()); ok {
			pqMu.Lock()
			e := pqRing[a]
			fremd := pqFremd[strings.ToLower(sess.identity.FundusID)]
			w := gin.H{"adresse": a.Hex(), "bereit": e != nil}
			if e != nil {
				w["unterwegs"] = e.pending != 0 && time.Now().Unix()-e.pending < 600
				if e.fehler != "" {
					w["fehler"] = e.fehler
				}
			}
			pqMu.Unlock()
			onchain := s.chain.PQKey(a)
			w["hinterlegt"] = onchain != nil
			switch {
			case onchain != nil && e != nil && !bytes.Equal(onchain, e.pub):
				w["hinweis"] = "Für diese Wallet ist ein anderer ML-DSA-Schlüssel hinterlegt als der dieser Anmeldung. Bitte die Wallet mit ihren eigenen Seed-Wörtern neu hinterlegen."
			case onchain != nil && e == nil:
				w["hinweis"] = "Diese Wallet ist geschützt, aber dieser Anmeldung fehlt ihr ML-DSA-Schlüssel – sie kann nicht senden. Bitte die Wallet mit ihren Seed-Wörtern neu hinterlegen."
			case e == nil && fremd:
				w["hinweis"] = "Diese Wallet stammt nicht aus deinen Login-Wörtern. Bitte einmal neu hinterlegen (Seed-Wörter der Wallet eingeben), damit sie den quantensicheren Schlüssel bekommt."
			case e == nil:
				w["hinweis"] = "Der quantensichere Schlüssel wird noch vorbereitet."
			}
			out["wallet"] = w
		}
	}
	c.JSON(http.StatusOK, out)
}
