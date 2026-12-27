// Package soundcarrot indexe l'annuaire de podcasts pour enfants SoundCarrot
// (espagnol et francais) a partir de ses pages publiques : plan du site, fiche
// JSON-LD de chaque emission et plan des episodes. L'audio vient toujours du
// flux RSS de l'editeur. Les pages que robots.txt interdit (/search, /json)
// ne sont pas lues.
package soundcarrot

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Langues indexees, dans l'ordre d'affichage.
var Langues = []string{"es", "fr"}

// dossiers : le nom de la rubrique est traduit dans les adresses du site.
var dossiers = map[string]string{"es": "explorar", "fr": "explorer"}

const (
	agent       = "Merlinus/0.1"
	parallele   = 4         // requetes simultanees : on reste poli
	tailleFiche = 256 << 10 // les ages sont vers 135 Ko dans la page
	taillePlan  = 8 << 20
	maxEpisodes = 60 // fiches d'episode lues par recherche
)

// Show est une emission referencee. Cle = "es/slug".
type Show struct {
	Cle    string   `json:"cle"`
	Titre  string   `json:"titre"`
	Desc   string   `json:"desc"`
	Image  string   `json:"image"`
	Auteur string   `json:"auteur"`
	Flux   string   `json:"flux"`
	Ages   []string `json:"ages,omitempty"`
}

// Episode est une adresse d'episode : emission et mots de son titre.
type Episode struct {
	Cle  string `json:"cle"`
	Slug string `json:"slug"`
}

type Client struct {
	HTTP *http.Client
	Base string
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 25 * time.Second}, Base: "https://soundcarrot.com"}
}

var (
	reLoc   = regexp.MustCompile(`<loc>\s*([^<]+?)\s*</loc>`)
	reCle   = regexp.MustCompile(`^(es|fr)/[a-z0-9-]+$`)
	reSlug  = regexp.MustCompile(`^[a-z0-9-]+$`)
	reFiche = regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)
)

// CleValide protege la construction d'adresses a partir d'un identifiant.
func CleValide(cle string) bool { return reCle.MatchString(cle) }

// lire reessaie une fois apres un refus passager (trop de demandes, panne).
func (c *Client) lire(u string, max int64) ([]byte, error) {
	body, statut, err := c.lireUneFois(u, max)
	if statut == http.StatusTooManyRequests || statut >= 500 {
		time.Sleep(2 * time.Second)
		body, _, err = c.lireUneFois(u, max)
	}
	return body, err
}

func (c *Client) lireUneFois(u string, max int64) ([]byte, int, error) {
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", agent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("SoundCarrot : HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, max))
	return body, resp.StatusCode, err
}

// chemins renvoie les segments apres "explorar" de chaque adresse d'un plan,
// pour les langues indexees.
func (c *Client) chemins(plan string) ([][]string, error) {
	body, err := c.lire(c.Base+plan, taillePlan)
	if err != nil {
		return nil, err
	}
	out := [][]string{}
	for _, m := range reLoc.FindAllSubmatch(body, -1) {
		u, err := url.Parse(string(m[1]))
		if err != nil {
			continue
		}
		p := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(p) >= 3 && dossiers[p[0]] == p[1] && reCle.MatchString(p[0]+"/"+p[2]) {
			out = append(out, append([]string{p[0]}, p[2:]...))
		}
	}
	return out, nil
}

type fiche struct {
	Type        string `json:"@type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Image       string `json:"image"`
	WebFeed     string `json:"webFeed"`
	Author      struct {
		Name string `json:"name"`
	} `json:"author"`
	ages []string
}

var reAges = regexp.MustCompile(`data-podcast-ages="([^"]*)"`)

// ages lit les tranches d'age affichees sur la fiche d'une emission.
func ages(body []byte) []string {
	m := reAges.FindSubmatch(body)
	if m == nil {
		return nil
	}
	var l, out []string
	if json.Unmarshal([]byte(html.UnescapeString(string(m[1]))), &l) != nil {
		return nil
	}
	for _, a := range l {
		if a == "Under-5s" || a == "6-10" || a == "11plus" {
			out = append(out, a)
		}
	}
	return out
}

func (c *Client) fiche(chemin, genre string) (fiche, error) {
	body, err := c.lire(c.Base+chemin, tailleFiche)
	if err != nil {
		return fiche{}, err
	}
	for _, m := range reFiche.FindAllSubmatch(body, -1) {
		var f fiche
		if json.Unmarshal(m[1], &f) == nil && f.Type == genre {
			f.ages = ages(body)
			return f, nil
		}
	}
	return fiche{}, errors.New("SoundCarrot : fiche introuvable")
}

// Show lit la fiche d'une emission.
func (c *Client) Show(cle string) (Show, error) {
	if !CleValide(cle) {
		return Show{}, errors.New("SoundCarrot : identifiant invalide")
	}
	lang, slug, _ := strings.Cut(cle, "/")
	f, err := c.fiche("/"+lang+"/"+dossiers[lang]+"/"+slug+"/", "PodcastSeries")
	if err != nil {
		return Show{}, err
	}
	if !strings.HasPrefix(f.WebFeed, "https://") && !strings.HasPrefix(f.WebFeed, "http://") {
		return Show{}, errors.New("SoundCarrot : emission sans flux")
	}
	return Show{Cle: cle, Titre: f.Name, Desc: sansBalises(f.Description), Image: f.Image, Auteur: f.Author.Name, Flux: f.WebFeed, Ages: f.ages}, nil
}

var reBalise = regexp.MustCompile(`<[^>]*>`)

func sansBalises(s string) string { return strings.TrimSpace(reBalise.ReplaceAllString(s, " ")) }

// Index lit les fiches de toutes les emissions, sauf celles deja connues :
// une indexation interrompue (site qui freine) reprend ou elle en etait.
// Complet = faux si plus d'une fiche sur dix manque.
func (c *Client) Index(connues []Show) (shows []Show, complet bool, err error) {
	chemins, err := c.chemins("/sitemap-shows.xml")
	if err != nil {
		return nil, false, err
	}
	var cles []string
	for _, lang := range Langues {
		for _, p := range chemins {
			if p[0] == lang && len(p) == 2 {
				cles = append(cles, p[0]+"/"+p[1])
			}
		}
	}
	lus := make([]Show, len(cles))
	deja := map[string]Show{}
	for _, s := range connues {
		deja[s.Cle] = s
	}
	enParallele(len(cles), func(i int) {
		if s, ok := deja[cles[i]]; ok {
			lus[i] = s
		} else if s, err := c.Show(cles[i]); err == nil {
			lus[i] = s
		}
	})
	for _, s := range lus {
		if s.Cle != "" {
			shows = append(shows, s)
		}
	}
	if len(shows) == 0 {
		return nil, false, errors.New("SoundCarrot : aucune emission lue")
	}
	return shows, len(shows)*10 >= len(cles)*9, nil
}

// Episodes lit le plan des episodes (quelques Mo compresses). Si une partie
// echoue, renvoie ce qui a ete lu avec l'erreur.
func (c *Client) Episodes() ([]Episode, error) {
	body, err := c.lire(c.Base+"/sitemap.xml", taillePlan)
	if err != nil {
		return nil, err
	}
	var plans []string
	for _, m := range reLoc.FindAllSubmatch(body, -1) {
		if u, err := url.Parse(string(m[1])); err == nil && strings.HasPrefix(u.Path, "/sitemap-episodes/") {
			plans = append(plans, u.Path)
		}
	}
	lus := make([][]Episode, len(plans))
	erreurs := make([]error, len(plans))
	enParallele(len(plans), func(i int) {
		chemins, err := c.chemins(plans[i])
		erreurs[i] = err
		for _, p := range chemins {
			if len(p) == 3 && reSlug.MatchString(p[2]) {
				lus[i] = append(lus[i], Episode{Cle: p[0] + "/" + p[1], Slug: p[2]})
			}
		}
	})
	var out []Episode
	for _, l := range lus {
		out = append(out, l...)
	}
	return out, errors.Join(erreurs...)
}

// TitresEpisodes lit le vrai titre (avec ses accents) de quelques episodes.
func (c *Client) TitresEpisodes(eps []Episode) []string {
	if len(eps) > maxEpisodes {
		eps = eps[:maxEpisodes]
	}
	out := make([]string, len(eps))
	enParallele(len(eps), func(i int) {
		lang, slug, _ := strings.Cut(eps[i].Cle, "/")
		if f, err := c.fiche("/"+lang+"/"+dossiers[lang]+"/"+slug+"/"+eps[i].Slug+"/", "PodcastEpisode"); err == nil {
			out[i] = f.Name
		}
	})
	return out
}

func enParallele(n int, f func(int)) {
	var wg sync.WaitGroup
	jetons := make(chan struct{}, parallele)
	for i := range n {
		wg.Add(1)
		jetons <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-jetons }()
			f(i)
		}()
	}
	wg.Wait()
}
