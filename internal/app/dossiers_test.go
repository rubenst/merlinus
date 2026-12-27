package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/louis49/merlinus/internal/playlist"
)

const travailDossiers = `[{"uuid":"11111111-1111-4111-8111-111111111111","title":"Cat","child":[
 {"uuid":"22222222-2222-4222-8222-222222222222","title":"Dossier","_new":true,"_dossier":true,"child":[
  {"uuid":"33333333-3333-4333-8333-333333333333","title":"Sous","_new":true,"_dossier":true,"child":[
   {"uuid":"44444444-4444-4444-8444-444444444444","title":"Histoire"}]}]},
 {"uuid":"55555555-5555-4555-8555-555555555555","title":"Vide","_new":true,"_dossier":true,"child":[]},
 {"uuid":"66666666-6666-4666-8666-666666666666","title":"Videe","child":[]}]}]`

// Dossiers imbriques publies, dossiers vides ecartes, histoire deja sur la
// boite deplacee sans etre "nouvelle" ni perdue.
func TestDossiersImbriques(t *testing.T) {
	var travail []wNode
	if err := json.Unmarshal([]byte(travailDossiers), &travail); err != nil {
		t.Fatal(err)
	}
	publie, _, retirees, nouveaux, err := reconcilierLocal(travail)
	if err != nil {
		t.Fatal(err)
	}
	cat := publie[0]
	if len(cat.Children) != 1 || cat.Children[0].Children[0].Children[0].Title != "Histoire" {
		t.Fatalf("arbre inattendu : %+v", cat.Children)
	}
	if len(nouveaux) != 2 {
		t.Errorf("nouveaux = %v, attendu les deux dossiers seulement", nouveaux)
	}
	if !retirees["66666666-6666-4666-8666-666666666666"] {
		t.Errorf("dossier vide de la boite non declare retire : %v", retirees)
	}

	// Aller-retour par le format binaire de la boite : la profondeur est gardee.
	lu, err := playlist.BuildTree(playlist.SerialiserArbreV2(publie, nil))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(lu)
	if !strings.Contains(string(b), `"title":"Histoire"`) {
		t.Errorf("histoire perdue apres serialisation : %s", b)
	}
	t.Logf("arbre relu : %s", b)
}
