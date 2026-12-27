package app

import (
	"encoding/json"
	"testing"

	"github.com/louis49/merlinus/internal/playlist"
)

func noeudsTest(t *testing.T, s string) []noeud {
	t.Helper()
	var l []noeud
	if err := json.Unmarshal([]byte(s), &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestCompleterRemetSansRetirer(t *testing.T) {
	boite := noeudsTest(t, `[{"uuid":"c1","title":"Musique","child":[{"uuid":"officiel","title":"Officiel"}]}]`)
	avant := noeudsTest(t, `[{"uuid":"autre","title":"Musique","child":[{"uuid":"a","title":"A"},
		{"uuid":"d","title":"Dossier","child":[{"uuid":"b","title":"B"},{"uuid":"perdu","title":"P"}]}]}]`)
	out := completer(boite, avant, func(f noeud, _ bool) noeud {
		if texte(f, "uuid") == "perdu" {
			return nil
		}
		f["_new"] = true
		return f
	})
	idx := map[string]noeud{}
	indexer(out, idx)
	if len(out) != 1 || idx["officiel"] == nil || idx["a"] == nil || idx["b"] == nil || idx["perdu"] != nil {
		t.Fatalf("fusion : %v", out)
	}
	if !vrai(idx["a"], "_new") || vrai(idx["d"], "_new") || !vrai(idx["d"], "_dossier") || len(enfants(idx["d"])) != 1 {
		t.Fatalf("drapeaux : %v", out)
	}
}

// L'application officielle remplace la playlist et efface les fichiers : la
// recuperation puis la synchro remettent tout, en gardant son contenu a elle.
func TestRecupererApresApplicationOfficielle(t *testing.T) {
	mac := boiteVierge(t, "02:00:00:00:5c:77")
	b := preparerPublication(t, mac)
	a := NewApp()
	if err := a.publierEditions(b.connecter(), mac); err != nil {
		t.Fatal(err)
	}
	const officiel = "b0000000-0000-4000-8000-000000000001"
	b.poserPlaylist([]*playlist.Node{
		{UUID: pCat, Title: "Cat", Children: []*playlist.Node{{UUID: officiel, Title: "Officiel"}}},
		{UUID: pFav, Title: "Merlin_favorite", Favorite: 1, Children: []*playlist.Node{}},
	})
	for _, u := range []string{pH1, pH3} {
		delete(b.fichiers, u+".mp3")
		delete(b.fichiers, u+".jpg")
	}
	effacees, err := a.histoiresEffacees(b.connecter(), mac)
	if err != nil || len(effacees) != 2 {
		t.Fatalf("effacees : %v (%v)", effacees, err)
	}
	if err := a.IgnorerEffacement(mac, effacees[:1]); err != nil {
		t.Fatal(err)
	}
	if l, _ := a.histoiresEffacees(b.connecter(), mac); len(l) != 1 {
		t.Fatalf("apres ignorer : %v", l)
	}
	res, err := a.recupererContenu(b.connecter(), mac)
	if err != nil {
		t.Fatal(err)
	}
	// H3 a ses fichiers sur la machine ; H1 (jamais importee ici) est perdue.
	if res.Restaures != 1 || res.Perdus != 1 {
		t.Fatalf("resultat : %+v", res)
	}
	if !a.EditionsEnAttente(mac) {
		t.Fatal("la synchronisation devrait etre proposee")
	}
	if err := a.publierEditions(b.connecter(), mac); err != nil {
		t.Fatal(err)
	}
	u := playlist.UUIDs(b.arbreAdopte())
	if !u[officiel] || !u[pH3] || u[pH2] {
		t.Fatalf("arbre adopte : %v", u)
	}
	if len(b.fichiers[pH3+".mp3"]) != 4000 {
		t.Fatal("audio non renvoye")
	}
}
