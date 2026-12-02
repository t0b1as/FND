package api

import "testing"

func TestQuartettAirlineR950(t *testing.T) {
	for ein, aus := range map[string]string{"Deutsche Lufthansa AG": "Deutsche Lufthansa", "Lufthansa": "Lufthansa",
		"Ryanair DAC": "Ryanair DAC", "easyJet Europe Airline GmbH": "easyJet Europe Airline", "": "", "KLM N.V.": "KLM"} {
		if g := quartettAirline(&flugSumme{Airline: ein}); g != aus {
			t.Errorf("%q → %q, erwartet %q", ein, g, aus)
		}
	}
	if typAirlineSuche("", "Airbus A321") != "Airbus A321" || typAirlineSuche("Lufthansa", "Airbus A321") != "Lufthansa | Airbus A321" {
		t.Fatal("Schlüssel")
	}
	if a, ty := typAirlineTeilen("Lufthansa | Airbus A321"); a != "Lufthansa" || ty != "Airbus A321" {
		t.Fatal("Teilen")
	}
}

func TestAirlineTitelPasstR950(t *testing.T) {
	fall := []struct {
		airline, titel string
		ok             bool
	}{
		{"Lufthansa", "File:Lufthansa Airbus A321-231 D-AIDA.jpg", true},
		{"Deutsche Lufthansa", "File:D-AIEL Lufthansa A321 FRA.jpg", true},
		{"Lufthansa", "File:American Airlines Airbus A321 N123AA.jpg", false},
		{"Lufthansa", "File:Lufthansa Airbus A321 cockpit.jpg", false},
		{"Lufthansa", "File:Lufthansa Boeing 747-8 D-ABYA.jpg", false},
		{"Air France", "File:Air_France_Airbus_A321_F-GTAE.jpg", true},
	}
	for _, f := range fall {
		if g := airlineTitelPasst(f.airline, "Airbus A321", f.titel); g != f.ok {
			t.Errorf("%s / %s: %v", f.airline, f.titel, g)
		}
	}
}
