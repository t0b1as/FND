package api

import "testing"

func TestTunnelPfadR989(t *testing.T) {
	for _, p := range []string{"/", "/listings?q=1", "/api/v1/x%2Fy", "//doppelt"} {
		if !tunnelPfadGueltig(p) {
			t.Error("abgelehnt: ", p)
		}
	}
	for _, p := range []string{"", ":3000/api", ":8188/", "@fremd.example/", ".fremd.example/", "x"} {
		if tunnelPfadGueltig(p) {
			t.Error("angenommen: ", p)
		}
	}
}
