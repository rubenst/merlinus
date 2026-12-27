package app

// Source "tous" : les quatre catalogues interroges en meme temps. Chaque serie
// garde le nom de sa source, pour s'ouvrir et se suivre comme depuis son onglet.

import (
	"strings"
	"sync"

	"github.com/louis49/merlinus/internal/itunes"
	"github.com/louis49/merlinus/internal/soundcarrot"
)

const sourceTous = "tous"

var sourcesReunies = []string{"radiofrance", sourceEspana, sourceSoundCarrot, "itunes"}

// reunirSources interroge chaque source en parallele. Une source en panne est
// ignoree (elle est journalisee) ; l'erreur n'est rendue que si toutes echouent.
func reunirSources(lire func(source string) ([]itunes.Podcast, error)) ([][]itunes.Podcast, error) {
	listes := make([][]itunes.Podcast, len(sourcesReunies))
	erreurs := make([]error, len(sourcesReunies))
	var wg sync.WaitGroup
	for i, source := range sourcesReunies {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := lire(source)
			for j := range l {
				l[j].Source = source
			}
			listes[i], erreurs[i] = l, err
		}()
	}
	wg.Wait()
	for _, err := range erreurs {
		if err == nil {
			return listes, nil
		}
	}
	return nil, erreurs[0]
}

// melanger alterne les sources, pour qu'aucune n'occupe le haut de la liste, et
// ecarte les doublons (une meme serie iTunes existe dans deux boutiques). Avec
// des mots cherches : titres correspondants, puis episodes, puis le reste.
func melanger(listes [][]itunes.Podcast, mots []string) []itunes.Podcast {
	rangs := make([][]itunes.Podcast, 3)
	vus := map[string]bool{}
	for i, reste := 0, true; reste; i++ {
		reste = false
		for _, l := range listes {
			if i >= len(l) {
				continue
			}
			reste = true
			p := l[i]
			if vus[p.ID] {
				continue
			}
			vus[p.ID] = true
			titre := sansAccentsES(strings.ToLower(p.Title))
			rang := 2
			switch {
			case len(mots) > 0 && contientMots(titre, mots):
				rang = 0
			case p.EpisodeMatch != "":
				rang = 1
			}
			rangs[rang] = append(rangs[rang], p)
		}
	}
	out := []itunes.Podcast{}
	for _, r := range rangs {
		out = append(out, r...)
	}
	return out
}

func contientMots(texte string, mots []string) bool {
	for _, m := range mots {
		if !strings.Contains(texte, m) {
			return false
		}
	}
	return true
}

func motsCherches(terme string) []string {
	return soundcarrot.Mots(sansAccentsES(strings.ToLower(terme)))
}
