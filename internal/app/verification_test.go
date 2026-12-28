package app

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"

	"github.com/louis49/merlinus/internal/library"
	"github.com/louis49/merlinus/internal/playlist"
	"github.com/louis49/merlinus/internal/store"
)

// Un ajout synchronise par Merlinus ne doit pas passer pour une modification
// faite ailleurs : l'etagere « Derniers ajouts » est regeneree avant envoi, et
// la comparaison se faisait sur la playlist de la boite ainsi retouchee.
func TestAjoutSansVerificationComplete(t *testing.T) {
	const (
		der = "a0000000-0000-4000-8000-0000000000d1"
		pH4 = "a0000000-0000-4000-8000-0000000000e4"
	)
	mac := boiteVierge(t, "02:00:00:00:aa:31")
	b := preparerPublication(t, mac)
	b.poserPlaylist(append(arbreReel(), &playlist.Node{UUID: der, Title: "Derniers ajouts", Children: []*playlist.Node{}}))
	a := NewApp()
	if err := a.publierEditions(b.connecter(), mac); err != nil {
		t.Fatal(err)
	}
	travail := `[{"uuid":"` + pCat + `","title":"Cat","child":[
		{"uuid":"` + pH1 + `","title":"H1"},{"uuid":"` + pH3 + `","title":"H3"},
		{"uuid":"` + pH4 + `","title":"H4","_new":true}]}]`
	for rel, d := range map[string][]byte{
		ficTravail(mac):                 []byte(travail),
		library.CheminAudio(pH4, "mp3"): contenu("4", 4000),
		library.CheminIllustration(pH4): contenu("5", 600),
	} {
		if err := store.Save(rel, d); err != nil {
			t.Fatal(err)
		}
	}
	var journal bytes.Buffer
	log.SetOutput(&journal)
	defer log.SetOutput(os.Stderr)
	if err := a.publierEditions(b.connecter(), mac); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.fichiers[pH4+".mp3"]; !ok {
		t.Fatal("ajout non envoye")
	}
	if strings.Contains(journal.String(), "complete : true") {
		t.Fatalf("verification complete relancee a tort :\n%s", journal.String())
	}
}
