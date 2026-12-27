package app

// Recuperation apres l'application officielle : sa synchro remplace la playlist
// de la boite et efface ce que Merlinus y avait mis. Merlinus garde sur la
// machine le dernier etat qu'il a ecrit ; la recuperation remet dans l'arbre de
// travail ce qui manque sur la boite, SANS rien retirer de ce que l'application
// officielle y a ajoute. Rien n'est ecrit sur la boite avant la synchronisation.

import (
	"encoding/json"

	"github.com/louis49/merlinus/internal/device"
	"github.com/louis49/merlinus/internal/library"
	"github.com/louis49/merlinus/internal/playlist"
	"github.com/louis49/merlinus/internal/store"
)

func ficReference(mac string) string { return dirCacheBoite(mac) + "/reference.json" }

// Recuperation resume le resultat pour l'interface.
type Recuperation struct {
	Restaures int `json:"restaures"` // histoires remises dans l'arbre de travail
	Perdus    int `json:"perdus"`    // manquantes mais sans fichier sur cette machine
}

type noeud = map[string]any

func lireArbreNoeuds(fic string) []noeud {
	var l []noeud
	if d, err := store.Load(fic); err == nil {
		_ = json.Unmarshal(d, &l)
	}
	return l
}

func versNoeuds(arbre []*playlist.Node) []noeud {
	var l []noeud
	if d, err := json.Marshal(arbre); err == nil {
		_ = json.Unmarshal(d, &l)
	}
	return l
}

func texte(n noeud, cle string) string { s, _ := n[cle].(string); return s }
func vrai(n noeud, cle string) bool {
	switch v := n[cle].(type) {
	case bool:
		return v
	case float64:
		return v != 0
	}
	return false
}

func enfants(n noeud) []noeud {
	switch l := n["child"].(type) {
	case []noeud:
		return l
	case []any:
		out := make([]noeud, 0, len(l))
		for _, e := range l {
			if m, ok := e.(noeud); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}

func indexer(l []noeud, idx map[string]noeud) {
	for _, n := range l {
		idx[texte(n, "uuid")] = n
		indexer(enfants(n), idx)
	}
}

// completer ajoute a cible les noeuds de source dont l'uuid n'y figure nulle
// part. copie decide du sort d'une feuille absente (nil : on la laisse).
// Les categories systeme sont ignorees.
func completer(cible, source []noeud, copie func(feuille noeud, radio bool) noeud) []noeud {
	idx := map[string]noeud{}
	indexer(cible, idx)

	var cloner func(n noeud, radio bool, niveau int) noeud
	cloner = func(n noeud, radio bool, niveau int) noeud {
		radio = radio || vrai(n, "webradio")
		kids := enfants(n)
		if len(kids) == 0 && niveau > 1 {
			if idx[texte(n, "uuid")] != nil {
				return nil // deja la, seulement rangee ailleurs
			}
			return copie(n, radio)
		}
		c := noeud{}
		for k, v := range n {
			c[k] = v
		}
		l := []noeud{}
		for _, k := range kids {
			if x := cloner(k, radio, niveau+1); x != nil {
				l = append(l, x)
			}
		}
		if len(l) == 0 && (niveau > 1 || len(kids) > 0) && !radio {
			return nil
		}
		c["child"] = l
		if niveau > 1 {
			c["_dossier"] = true
		}
		return c
	}

	var fusion func(dest []noeud, src []noeud, radio bool, niveau int) []noeud
	fusion = func(dest, src []noeud, radio bool, niveau int) []noeud {
		for _, s := range src {
			if niveau == 1 && playlist.EstCategorieSysteme(texte(s, "title")) {
				continue
			}
			d := idx[texte(s, "uuid")]
			if d == nil && niveau == 1 { // categorie recreee sous le meme nom
				for _, x := range dest {
					if texte(x, "title") == texte(s, "title") {
						d = x
						break
					}
				}
			}
			if d != nil {
				if _, ok := d["add_time"]; !ok && s["add_time"] != nil {
					d["add_time"] = s["add_time"]
				}
				if len(enfants(s)) > 0 {
					d["child"] = fusion(enfants(d), enfants(s), radio || vrai(s, "webradio"), niveau+1)
				}
				continue
			}
			if x := cloner(s, radio, niveau); x != nil {
				dest = append(dest, x)
				indexer([]noeud{x}, idx)
			}
		}
		return dest
	}
	return fusion(cible, source, false, 1)
}

// memoriserEffacement garde l'etat connu quand la boite ne contient plus tout ce
// que Merlinus y avait ecrit. A appeler AVANT que le cache ne soit remplace.
func memoriserEffacement(mac string, reel []*playlist.Node) {
	cache := lireArbreNoeuds(ficArbre(mac))
	surBoite := playlist.UUIDs(reel)
	idx := map[string]noeud{}
	indexer(cache, idx)
	for u := range idx {
		if !surBoite[u] {
			garde := completer(cache, lireArbreNoeuds(ficReference(mac)), func(f noeud, _ bool) noeud { return f })
			if d, err := json.Marshal(garde); err == nil {
				_ = store.Save(ficReference(mac), d)
			}
			return
		}
	}
}

// oublierRetraits retire de la reference ce que l'utilisateur a lui-meme enleve.
func oublierRetraits(mac string, retires map[string]bool) {
	if len(retires) == 0 || !store.Has(ficReference(mac)) {
		return
	}
	var filtre func(l []noeud) []noeud
	filtre = func(l []noeud) []noeud {
		out := []noeud{}
		for _, n := range l {
			if retires[texte(n, "uuid")] {
				continue
			}
			if _, ok := n["child"]; ok {
				n["child"] = filtre(enfants(n))
			}
			out = append(out, n)
		}
		return out
	}
	if d, err := json.Marshal(filtre(lireArbreNoeuds(ficReference(mac)))); err == nil {
		_ = store.Save(ficReference(mac), d)
	}
}

// feuilleRecuperable prepare une histoire absente de la boite pour l'envoi, si
// son audio et son illustration sont encore sur la machine.
func feuilleRecuperable(mac string, res *Recuperation) func(noeud, bool) noeud {
	return func(f noeud, radio bool) noeud {
		u := texte(f, "uuid")
		c := noeud{}
		for k, v := range f {
			c[k] = v
		}
		if radio {
			return c
		}
		if uuidMediaValide(u) != nil || library.ExtensionAudio(u) == "" {
			res.Perdus++
			return nil
		}
		if !store.Has(library.CheminIllustration(u)) {
			img, err := store.Load(cheminAffichage(mac, u))
			if err != nil || store.Save(library.CheminIllustration(u), img) != nil {
				res.Perdus++
				return nil
			}
		}
		c["_new"] = true
		res.Restaures++
		return c
	}
}

// RecupererContenu relit la boite et remet dans l'arbre de travail ce que
// Merlinus y avait mis et qui n'y est plus.
func (a *App) RecupererContenu(mac string) (Recuperation, error) {
	var res Recuperation
	err := a.connecterPourEcrire(mac, func(c *device.Client) (e error) {
		res, e = a.recupererContenu(c, mac)
		return e
	})
	return res, err
}

func (a *App) recupererContenu(c *device.Client, mac string) (Recuperation, error) {
	var res Recuperation
	err := func() error {
		items, _, err := a.lirePlaylistBoite(c)
		if err != nil {
			return errDetail("err_lecture_playlist", err)
		}
		reel, err := playlist.BuildTree(items)
		if err != nil {
			return errDetail("err_reconstruction_arbre", err)
		}
		memoriserEffacement(mac, reel)

		base := []noeud{}
		for _, n := range versNoeuds(reel) {
			if !playlist.EstCategorieSysteme(texte(n, "title")) {
				if _, ok := n["child"]; !ok {
					n["child"] = []noeud{}
				}
				base = append(base, n)
			}
		}
		travail := base
		if t := lireArbreNoeuds(ficTravail(mac)); len(t) > 0 { // editions en attente
			travail = completer(t, base, func(f noeud, _ bool) noeud { return f })
		}
		source := completer(lireArbreNoeuds(ficArbre(mac)), lireArbreNoeuds(ficReference(mac)),
			func(f noeud, _ bool) noeud { return f })
		travail = completer(travail, source, feuilleRecuperable(mac, &res))

		d, err := json.Marshal(travail)
		if err != nil {
			return errDetail("err_serialisation", err)
		}
		cache, err := json.MarshalIndent(reel, "", "  ")
		if err != nil {
			return errDetail("err_serialisation", err)
		}
		if err := store.Save(ficTravail(mac), d); err != nil {
			return errDetail("err_export_arbre", err)
		}
		// Le cache reflete desormais la boite ; la reference garde l'ancien etat.
		if err := store.Save(ficArbre(mac), cache); err != nil {
			return errDetail("err_export_arbre", err)
		}
		_ = store.Remove(ficVerificationMedias(mac)) // reverifier tous les fichiers
		return nil
	}()
	return res, err
}

func ficIgnores(mac string) string { return dirCacheBoite(mac) + "/effacements-ignores.json" }

func lireIgnores(mac string) map[string]bool {
	m := map[string]bool{}
	if d, err := store.Load(ficIgnores(mac)); err == nil {
		_ = json.Unmarshal(d, &m)
	}
	return m
}

// DetecterEffacement liste les histoires que Merlinus avait envoyees et qui ne
// sont plus sur la boite, hors celles deja ignorees. Lecture seule ; boite
// occupee, absente ou autre : liste vide (on reessaiera a la prochaine connexion).
func (a *App) DetecterEffacement(mac string) []string {
	out := []string{}
	_ = a.sonderBoite(mac, func(c *device.Client) error {
		if err := a.relireBoite(c, mac); err != nil {
			return err
		}
		l, err := a.histoiresEffacees(c, mac)
		if err == nil {
			out = l
		}
		return err
	})
	return out
}

func (a *App) histoiresEffacees(c *device.Client, mac string) ([]string, error) {
	items, _, err := a.lirePlaylistBoite(c)
	if err != nil {
		return nil, err
	}
	reel, err := playlist.BuildTree(items)
	if err != nil {
		return nil, err
	}
	garder := func(f noeud, _ bool) noeud { return f }
	connu := completer(lireArbreNoeuds(ficArbre(mac)), lireArbreNoeuds(ficReference(mac)), garder)
	ignores := lireIgnores(mac)
	out := []string{}
	completer(versNoeuds(reel), connu, func(f noeud, radio bool) noeud {
		if u := texte(f, "uuid"); !radio && !ignores[u] {
			out = append(out, u)
		}
		return f
	})
	return out, nil
}

// IgnorerEffacement : ne plus signaler ces histoires. Elles restent
// recuperables par le bouton de la page Boite.
func (a *App) IgnorerEffacement(mac string, uuids []string) error {
	m := lireIgnores(mac)
	for _, u := range uuids {
		m[u] = true
	}
	d, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return store.Save(ficIgnores(mac), d)
}

func ficNiveaux(mac string) string { return dirCacheBoite(mac) + "/niveaux.json" }

// LireNiveaux / EnregistrerNiveaux : classement choisi pour la boite (un ou deux
// niveaux) et dossiers retires a un niveau, au format de l'interface.
func (a *App) LireNiveaux(mac string) string {
	d, err := store.Load(ficNiveaux(mac))
	if err != nil {
		return ""
	}
	return string(d)
}

func (a *App) EnregistrerNiveaux(mac, contenu string) error {
	return store.Save(ficNiveaux(mac), []byte(contenu))
}

// retraitsDemandes : uuid marques a retirer dans l'arbre de travail (cascade).
func retraitsDemandes(travailJSON []byte) map[string]bool {
	var l []wNode
	_ = json.Unmarshal(travailJSON, &l)
	out := map[string]bool{}
	var marche func(ns []wNode, sousRem bool)
	marche = func(ns []wNode, sousRem bool) {
		for _, w := range ns {
			if r := sousRem || w.Rem; r && w.Child == nil {
				out[w.UUID] = true
			} else if r {
				out[w.UUID] = true
				marche(*w.Child, true)
			} else if w.Child != nil {
				marche(*w.Child, false)
			}
		}
	}
	marche(l, false)
	return out
}
