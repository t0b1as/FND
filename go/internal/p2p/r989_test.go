package p2p

import (
	"strings"
	"testing"

	"go.uber.org/zap"
)

func TestAnfrageAbsicherungR989(t *testing.T) {
	n := &Node{log: zap.NewNop()}
	if a := n.sicherBeantworten("x", "p", nil, func(string, []byte) []byte { var s []byte; i := 5; return s[:i] }); a != nil {
		t.Fatal("Antwort trotz Programmfehler")
	}
	if a := n.sicherBeantworten("x", "p", []byte("a"), func(_ string, d []byte) []byte { return d }); string(a) != "a" {
		t.Fatal("Antwort verloren")
	}
	if b, gross := anfrageLesen(strings.NewReader("hallo"), 5); gross || string(b) != "hallo" {
		t.Fatal(string(b), gross)
	}
	if _, gross := anfrageLesen(strings.NewReader("hallo!"), 5); !gross {
		t.Fatal("Obergrenze greift nicht")
	}
	if kurzText("abc", 10) != "abc" || kurzText("abcdef", 3) != "abc…" {
		t.Fatal("kurzText")
	}
}
