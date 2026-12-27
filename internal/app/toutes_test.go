package app

import (
	"errors"
	"testing"

	"github.com/louis49/merlinus/internal/itunes"
)

func TestSourcesReunies(t *testing.T) {
	listes, err := reunirSources(func(s string) ([]itunes.Podcast, error) {
		switch s {
		case "radiofrance":
			return nil, errors.New("en panne")
		case sourceEspana:
			return []itunes.Podcast{{ID: "1", Title: "Autre"}, {ID: "2", Title: "Los Dinosaurios"}}, nil
		case "itunes":
			return []itunes.Podcast{{ID: "1", Title: "Autre"}, {ID: "3", Title: "Encore", EpisodeMatch: "Dinosaurio"}}, nil
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	l := melanger(listes, motsCherches("dinosauri"))
	if len(l) != 3 || l[0].ID != "2" || l[1].ID != "3" || l[2].ID != "1" || l[0].Source != sourceEspana {
		t.Fatalf("%+v", l)
	}
	if _, err := reunirSources(func(string) ([]itunes.Podcast, error) { return nil, errors.New("hors ligne") }); err == nil {
		t.Fatal("toutes en panne : erreur attendue")
	}
}
