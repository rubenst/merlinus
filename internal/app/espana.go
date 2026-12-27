package app

// Source "espana" : les emissions enfants de RTVE (collection "Para peques en
// casa", lues par leur flux podcast public) puis les podcasts enfants de la
// boutique iTunes espagnole.

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/louis49/merlinus/internal/itunes"
	"github.com/louis49/merlinus/internal/soundcarrot"
)

const (
	sourceEspana = "espana"
	prefixeRTVE  = "rtve-"
)

// fluxRTVE est une variable : les tests la redirigent.
var fluxRTVE = func(programme string) string {
	return "https://api.rtve.es/api/adapter/programas/" + programme + "/audios.rss"
}

var programmesRTVE = []struct{ id, titre, image string }{
	{"1000883", "Sapiensantes", "https://img.rtve.es/imagenes/sapiensantes/01797268116053.png"},
	{"50172", "La estación azul de los niños", "https://img.rtve.es/imagenes/la-estacion-azul-de-los-ninos-lean/01788246442558.jpg"},
	{"1915", "Contando cuentos en Radio 5", "https://img.rtve.es/imagenes/contando-cuentos-en-radio-5/1624261464475.jpg"},
	{"70310", "La pequeteca", "https://img.rtve.es/imagenes/la-pequeteca/1681306320515.jpg"},
	{"175794", "Menudo planazo en Radio 5", "https://img.rtve.es/imagenes/menudo-planazo-en-radio-5/1693995932611.jpg"},
	{"1000886", "El profesor Melorock", "https://img.rtve.es/imagenes/el-profesor-melorock/01798015618049.jpg"},
	{"119930", "El árbol de la música", "https://img.rtve.es/imagenes/el-arbol-de-la-musica/01759829158045.jpg"},
	{"111771", "Crescendo", "https://img.rtve.es/imagenes/crescendo/1634634815202.jpg"},
	{"178070", "¿Y si...?", "https://img.rtve.es/imagenes/y-si/01727165207561.jpg"},
}

// seriesRTVE renvoie les emissions dont le titre contient le terme (toutes si
// le terme est vide).
func seriesRTVE(terme string) []itunes.Podcast {
	terme = sansAccentsES(terme)
	out := []itunes.Podcast{}
	for _, p := range programmesRTVE {
		if !strings.Contains(sansAccentsES(p.titre), terme) {
			continue
		}
		out = append(out, itunes.Podcast{
			ID: prefixeRTVE + p.id, UUID: itunes.UUIDDeterministe("rtve:programa:" + p.id),
			Title: p.titre, Artist: "RTVE", Image: p.image,
		})
	}
	return out
}

func sansAccentsES(s string) string {
	return strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u").
		Replace(strings.ToLower(strings.TrimSpace(s)))
}

// listeEspana : RTVE d'abord, puis le classement iTunes Espagne. Si iTunes est
// injoignable, les emissions RTVE restent affichees.
func (a *App) listeEspana() ([]itunes.Podcast, error) {
	out := seriesRTVE("")
	classement, err := a.es.Chart()
	if err != nil {
		return out, nil
	}
	if len(classement) > 60 {
		classement = classement[:60]
	}
	return append(out, classement...), nil
}

// episodesRTVE : pour chaque emission RTVE hors de "deja", le premier des 200
// derniers episodes dont le titre contient tous les mots.
func (a *App) episodesRTVE(terme string, deja []itunes.Podcast) []itunes.Podcast {
	mots := soundcarrot.Mots(sansAccentsES(terme))
	if len(mots) == 0 {
		return nil
	}
	vues := map[string]bool{}
	for _, p := range deja {
		vues[p.ID] = true
	}
	series := seriesRTVE("")
	trouves := make([]string, len(series))
	var wg sync.WaitGroup
	jetons := make(chan struct{}, 4)
	for i, s := range series {
		programme, ok := strings.CutPrefix(s.ID, prefixeRTVE)
		if !ok || vues[s.ID] {
			continue
		}
		wg.Add(1)
		jetons <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-jetons }()
			f, err := itunes.ParseFeedComplet(a.es.HTTP, fmt.Sprintf("%s?size=%d", fluxRTVE(programme), tailleRTVE))
			if err != nil {
				return // recherche "au mieux" : une emission muette n'echoue pas tout
			}
			for _, e := range f.Episodes {
				titre := sansAccentsES(strings.ToLower(e.Title))
				if !slices.ContainsFunc(mots, func(m string) bool { return !strings.Contains(titre, m) }) {
					trouves[i] = e.Title
					return
				}
			}
		}()
	}
	wg.Wait()
	out := []itunes.Podcast{}
	for i, titre := range trouves {
		if titre != "" {
			p := series[i]
			p.EpisodeMatch = titre
			out = append(out, p)
		}
	}
	return out
}

func (a *App) rechercheEspana(terme string) ([]itunes.Podcast, error) {
	out := seriesRTVE(terme)
	out = append(out, a.episodesRTVE(terme, out)...)
	series, err := a.es.Search(terme)
	if err != nil {
		if len(out) > 0 {
			return out, nil
		}
		return nil, err
	}
	deja := map[string]bool{}
	for _, p := range series {
		deja[p.ID] = true
	}
	if parEpisode, err := a.es.RechercheParEpisode(terme); err == nil {
		for _, p := range parEpisode {
			if !deja[p.ID] {
				deja[p.ID] = true
				series = append(series, p)
			}
		}
	}
	return append(out, series...), nil
}

// Sans "size" RTVE ne donne que les 20 derniers episodes ; une page en contient
// 200 au plus. On lit jusqu'a pagesRTVE pages.
const (
	tailleRTVE = 200
	pagesRTVE  = 10
)

func feedRTVE(hc *http.Client, flux string) (itunes.Feed, error) {
	page := func(n int) (itunes.Feed, error) {
		return itunes.ParseFeedComplet(hc, fmt.Sprintf("%s?size=%d&page=%d", flux, tailleRTVE, n))
	}
	f, err := page(1)
	// Des items sans audio sont ecartes : une page "pleine" peut en compter un
	// peu moins que la taille demandee.
	if err != nil || len(f.Episodes) < tailleRTVE/2 {
		return f, err
	}
	suites := make([][]itunes.Episode, pagesRTVE-1)
	var wg sync.WaitGroup
	jetons := make(chan struct{}, 4)
	for i := range suites {
		wg.Add(1)
		jetons <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-jetons }()
			if s, err := page(i + 2); err == nil {
				suites[i] = s.Episodes
			}
		}()
	}
	wg.Wait()
	vus := map[string]bool{}
	for _, e := range f.Episodes {
		vus[e.ID] = true
	}
	for _, s := range suites {
		if len(s) == 0 {
			break // fin du flux (ou page manquee) : pas de trou dans la liste
		}
		for _, e := range s {
			if !vus[e.ID] {
				vus[e.ID] = true
				f.Episodes = append(f.Episodes, e)
			}
		}
	}
	return f, nil
}

func (a *App) feedEspana(id string) (itunes.Feed, error) {
	if programme, ok := strings.CutPrefix(id, prefixeRTVE); ok {
		return feedRTVE(a.es.HTTP, fluxRTVE(programme))
	}
	return a.es.Feed(id)
}
