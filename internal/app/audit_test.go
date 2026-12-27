package app

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/louis49/merlinus/internal/library"
	"github.com/louis49/merlinus/internal/playlist"
	"github.com/louis49/merlinus/internal/store"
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
	if err := a.publierEditions(b.connecter(), mac); err == nil {
		t.Fatal("boite modifiee ailleurs : le premier envoi doit etre refuse")
	}
	arbre, err := a.ArbreBoite(mac)
	if err != nil || len(arbre) == 0 || arbre[0].Children[0].Title != "Officiel" {
		t.Fatalf("arbre de la boite non repris : %v", err)
	}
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

// Reorganisee par une autre application : son rangement est repris, l'ajout en
// attente est garde.
func TestRepriseBoiteGardeLesAjouts(t *testing.T) {
	mac := boiteVierge(t, "02:00:00:00:aa:04")
	a := NewApp()
	if err := store.Save(ficArbre(mac), []byte(`[{"uuid":"c","title":"Cat","child":[{"uuid":"h1","title":"Un"}]}]`)); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(ficTravail(mac), []byte(`[{"uuid":"c","title":"Cat","child":[{"uuid":"h1","title":"Un"},{"uuid":"s","title":"Serie","_new":true,"child":[{"uuid":"n","title":"Neuf","_new":true}]}]}]`)); err != nil {
		t.Fatal(err)
	}
	reel := []*playlist.Node{{UUID: "c", Title: "Cat", Children: []*playlist.Node{
		{UUID: "d", Title: "Dossier iPhone", Children: []*playlist.Node{{UUID: "h1", Title: "Un"}}}}}}
	change, err := a.reprendreBoite(mac, reel)
	if err != nil || !change {
		t.Fatalf("changement non vu (%v)", err)
	}
	got := places(lireArbreNoeuds(ficTravail(mac)), "", map[string]string{})
	if !maps.Equal(got, map[string]string{"c": "", "d": "c", "h1": "d", "s": "c", "n": "s"}) {
		t.Fatalf("travail : %v", got)
	}
	if change, _ := a.reprendreBoite(mac, reel); change {
		t.Fatal("boite inchangee vue comme modifiee")
	}
}

// Reimporter le meme fichier ne touche pas au classement ; un autre fichier de
// meme titre est signale.
func TestImportSignaleLesDoublons(t *testing.T) {
	boiteVierge(t, "02:00:00:00:aa:09")
	a := NewApp()
	dossier := t.TempDir()
	poser := func(nom string, octet byte) string {
		c := filepath.Join(dossier, nom)
		if err := os.WriteFile(c, bytes.Repeat([]byte{octet}, 2048), 0o600); err != nil {
			t.Fatal(err)
		}
		return c
	}
	a.ecrirePerso(nil) // les autres tests partagent le registre
	premier, err := a.importerChemin(poser("Chanson d'été.mp3", 1))
	if err != nil || premier.Deja || premier.Semblable != "" {
		t.Fatalf("premier import : %+v %v", premier, err)
	}
	a.RenommerHistoirePerso(premier.UUID, "Mon titre")
	a.DefinirGroupePerso(premier.UUID, "Disney")
	encore, err := a.importerChemin(poser("autre nom.mp3", 1))
	if err != nil || !encore.Deja || encore.Titre != "Mon titre" || encore.Groupe != "Disney" || len(a.lirePerso()) != 1 {
		t.Fatalf("meme fichier : %+v %v", encore, err)
	}
	proche, err := a.importerChemin(poser("mon titre (1).mp3", 2))
	if err != nil || proche.Deja || proche.Semblable != premier.UUID || len(a.lirePerso()) != 2 {
		t.Fatalf("meme titre : %+v %v", proche, err)
	}
}

// Un dossier depose garde son nom et ses sous-dossiers, sur deux niveaux.
func TestDossierDeposeGardeSaStructure(t *testing.T) {
	racine := filepath.Join(t.TempDir(), "Contes")
	for _, f := range []string{"a.mp3", "Grimm/b.mp3", "Grimm/Tome 1/c.m4a", ".cache/d.mp3", "notes.txt"} {
		c := filepath.Join(racine, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(c), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(c, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	chemins, groupes := deplierDossiers([]string{racine})
	got := []string{}
	for _, c := range chemins {
		got = append(got, filepath.Base(c)+"="+groupes[c])
	}
	slices.Sort(got)
	voulu := []string{"a.mp3=Contes", "b.mp3=Contes / Grimm", "c.m4a=Contes / Grimm"}
	if !slices.Equal(got, voulu) {
		t.Fatalf("%v", got)
	}
}
