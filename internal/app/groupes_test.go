package app

import "testing"

func TestNormaliserGroupe(t *testing.T) {
	for in, want := range map[string]string{
		"":               "",
		" Asterix ":      "Asterix",
		"Asterix/Albums": "Asterix / Albums",
		"/ A //  B / C":  "A / B",
		"A / B":          "A / B",
	} {
		if got := normaliserGroupe(in); got != want {
			t.Errorf("%q : %q, attendu %q", in, got, want)
		}
	}
}
