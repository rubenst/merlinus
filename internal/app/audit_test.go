package app

import (
	"slices"
	"testing"

	"github.com/louis49/merlinus/internal/library"
	"github.com/louis49/merlinus/internal/playlist"
)

// Effacee par l'application officielle puis synchro sans recuperer : l'audio doit
// survivre au menage du demarrage.
func TestMenageGardeLeRecuperable(t *testing.T) {
	mac := boiteVierge(t, "02:00:00:00:aa:01")
	b := preparerPublication(t, mac)
	a := NewApp()
	if err := a.publierEditions(b.connecter(), mac); err != nil {
		t.Fatal(err)
	}
	b.poserPlaylist([]*playlist.Node{
		{UUID: pCat, Title: "Cat", Children: []*playlist.Node{{UUID: "b0000000-0000-4000-8000-000000000001", Title: "Officiel"}}},
		{UUID: pFav, Title: "Merlin_favorite", Favorite: 1, Children: []*playlist.Node{}},
	})
	if err := a.publierEditions(b.connecter(), mac); err != nil {
		t.Fatal(err)
	}
	if _, _, err := purgerBibliotheque(); err != nil {
		t.Fatal(err)
	}
	if library.ExtensionAudio(pH3) == "" {
		t.Fatal("audio recuperable supprime par le menage")
	}
}

// Sur la boite et synchronisee (plus de travail) : suppression refusee.
func TestPersoSurLaBoiteNonSupprimable(t *testing.T) {
	mac := boiteVierge(t, "02:00:00:00:aa:02")
	b := preparerPublication(t, mac)
	a := NewApp()
	a.ecrirePerso(append(a.lirePerso(), HistoirePerso{UUID: pH3, Titre: "Perso", Ext: "mp3"}))
	if err := a.publierEditions(b.connecter(), mac); err != nil {
		t.Fatal(err)
	}
	if err := a.SupprimerHistoirePerso(pH3); err == nil || library.ExtensionAudio(pH3) == "" {
		t.Fatalf("suppression acceptee (%v)", err)
	}
}

func TestSerieAplatieResteSuivie(t *testing.T) {
	mac := boiteVierge(t, "02:00:00:00:aa:03")
	a := NewApp()
	if err := a.EnregistrerNiveaux(mac, `{"niveaux":1,"dossiers":[{"node":{"uuid":"serie"},"feuilles":["h1"]},{"node":{"uuid":"vide"},"feuilles":["h9"]}]}`); err != nil {
		t.Fatal(err)
	}
	e := a.avecDossiersAplatis(mac, EtatsUUID{SurBoite: []string{"h1"}})
	if !slices.Contains(e.SurBoite, "serie") || slices.Contains(e.SurBoite, "vide") {
		t.Fatalf("series suivies : %v", e.SurBoite)
	}
}
