package app

// Source "soundcarrot" : annuaire indexe sur la machine (garde 7 jours), audio
// lu dans le flux RSS de chaque editeur.

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/louis49/merlinus/internal/itunes"
	"github.com/louis49/merlinus/internal/soundcarrot"
	"github.com/louis49/merlinus/internal/store"
)

const (
	sourceSoundCarrot = "soundcarrot"
	ficSCShows        = "cache/soundcarrot/emissions-v2.json"
	ficSCEpisodes     = "cache/soundcarrot/episodes.json"
	dureeSC           = 7 * 24 * time.Hour
)

type cacheSC[T any] struct {
	Ts      int64 `json:"ts"`
	Partiel bool  `json:"partiel,omitempty"`
	Liste   []T   `json:"liste"`
}

// pauseReprise : delai avant de completer un annuaire partiel.
const pauseReprise = 10 * time.Minute

// lireCacheSC renvoie le cache (vide s'il est absent ou illisible).
func lireCacheSC[T any](fic string) cacheSC[T] {
	var c cacheSC[T]
	d, err := store.Load(fic)
	if err != nil || json.Unmarshal(d, &c) != nil {
		return cacheSC[T]{}
	}
	return c
}

func (c cacheSC[T]) age() time.Duration { return time.Since(time.Unix(c.Ts, 0)) }

func ecrireCacheSC[T any](fic string, c cacheSC[T]) {
	if d, err := json.Marshal(c); err == nil {
		_ = store.Save(fic, d)
	}
}

// emissionsSC : l'annuaire en cache 7 jours. Partiel, il est complete au plus
// toutes les 10 minutes sans relire ce qui est deja la. Un cache perime sert de
// secours si le site ne repond pas.
func (a *App) emissionsSC() ([]soundcarrot.Show, error) {
	a.muSC.Lock()
	defer a.muSC.Unlock()
	c := lireCacheSC[soundcarrot.Show](ficSCShows)
	perime := c.age() >= dureeSC
	if len(c.Liste) > 0 && !perime && (!c.Partiel || c.age() < pauseReprise) {
		return c.Liste, nil
	}
	var connues []soundcarrot.Show
	if c.Partiel && !perime {
		connues = c.Liste
	}
	shows, complet, err := a.sc.Index(connues)
	if err != nil || (perime && !complet && len(c.Liste) > len(shows)) {
		if len(c.Liste) > 0 {
			return c.Liste, nil
		}
		return nil, err
	}
	ecrireCacheSC(ficSCShows, cacheSC[soundcarrot.Show]{Ts: time.Now().Unix(), Partiel: !complet, Liste: shows})
	return shows, nil
}

func (a *App) episodesSC() []soundcarrot.Episode {
	a.muSC.Lock()
	defer a.muSC.Unlock()
	c := lireCacheSC[soundcarrot.Episode](ficSCEpisodes)
	ancien := c.Liste
	if len(ancien) > 0 && c.age() < dureeSC {
		return ancien
	}
	eps, err := a.sc.Episodes()
	if err != nil {
		journaliserCatalogue("episodes", sourceSoundCarrot, "", err)
		if len(ancien) > 0 {
			return ancien
		}
		return eps // lecture partielle : utilisee mais pas gardee
	}
	ecrireCacheSC(ficSCEpisodes, cacheSC[soundcarrot.Episode]{Ts: time.Now().Unix(), Liste: eps})
	return eps
}

func serieSC(s soundcarrot.Show) itunes.Podcast {
	return itunes.Podcast{
		ID: s.Cle, UUID: itunes.UUIDDeterministe("soundcarrot:" + s.Cle),
		Title: s.Titre, Artist: s.Auteur, Image: s.Image,
		Ages: s.Ages, Langue: s.Cle[:2],
	}
}

func (a *App) listeSoundCarrot() ([]itunes.Podcast, error) {
	shows, err := a.emissionsSC()
	if err != nil {
		return nil, err
	}
	out := make([]itunes.Podcast, 0, len(shows))
	for _, s := range shows {
		out = append(out, serieSC(s))
	}
	return out, nil
}

// rechercheSoundCarrot cherche dans les emissions puis dans les episodes.
func (a *App) rechercheSoundCarrot(terme string) ([]itunes.Podcast, error) {
	shows, err := a.emissionsSC()
	if err != nil {
		return nil, err
	}
	mots := soundcarrot.Mots(terme)
	out := []itunes.Podcast{}
	deja := map[string]bool{}
	mentions := []itunes.Podcast{}
	for _, s := range soundcarrot.Chercher(shows, mots) {
		if soundcarrot.TitreContient(s, mots) {
			deja[s.Cle] = true
			out = append(out, serieSC(s))
		} else {
			mentions = append(mentions, serieSC(s))
		}
	}
	parCle := map[string]soundcarrot.Show{}
	for _, s := range shows {
		parCle[s.Cle] = s
	}
	trouves := []soundcarrot.Episode{}
	for _, e := range soundcarrot.ChercherEpisodes(a.episodesSC(), mots, deja) {
		if _, ok := parCle[e.Cle]; ok {
			trouves = append(trouves, e)
		}
	}
	for i, titre := range a.sc.TitresEpisodes(trouves) {
		deja[trouves[i].Cle] = true
		p := serieSC(parCle[trouves[i].Cle])
		p.EpisodeMatch = titre
		out = append(out, p)
	}
	for _, p := range mentions {
		if !deja[p.ID] {
			out = append(out, p)
		}
	}
	return out, nil
}

func (a *App) feedSoundCarrot(id string) (itunes.Feed, error) {
	if !soundcarrot.CleValide(id) {
		return itunes.Feed{}, errors.New("SoundCarrot : identifiant invalide")
	}
	var show soundcarrot.Show
	for _, s := range lireCacheSC[soundcarrot.Show](ficSCShows).Liste {
		if s.Cle == id {
			show = s
		}
	}
	if show.Flux == "" {
		var err error
		if show, err = a.sc.Show(id); err != nil {
			return itunes.Feed{}, err
		}
	}
	return itunes.ParseFeedComplet(a.sc.HTTP, show.Flux)
}

// annoterAges reprend les ages de l'annuaire SoundCarrot deja en cache pour les
// series d'une autre source portant le meme titre. Ne declenche aucune lecture
// sur le reseau.
func annoterAges(series []itunes.Podcast) []itunes.Podcast {
	ages := map[string][]string{}
	for _, s := range lireCacheSC[soundcarrot.Show](ficSCShows).Liste {
		if len(s.Ages) > 0 {
			ages[titreComparable(s.Titre)] = s.Ages
		}
	}
	for i := range series {
		if len(series[i].Ages) == 0 {
			series[i].Ages = ages[titreComparable(series[i].Title)]
		}
	}
	return series
}

func titreComparable(t string) string { return strings.Join(soundcarrot.Mots(sansAccentsES(t)), " ") }
