package app

import (
	"encoding/json"
	"time"

	"github.com/louis49/merlinus/internal/device"
	"github.com/louis49/merlinus/internal/playlist"
	"github.com/louis49/merlinus/internal/store"
)

// evtBoiteRelue : la boite a ete reorganisee ailleurs, l'arbre affiche est a recharger.
const evtBoiteRelue = "boite:relue"

// places associe a chaque uuid celui de son dossier, hors categories systeme.
func places(l []noeud, parent string, out map[string]string) map[string]string {
	for _, n := range l {
		if parent == "" && playlist.EstCategorieSysteme(texte(n, "title")) {
			continue
		}
		u := texte(n, "uuid")
		out[u] = parent
		places(enfants(n), u, out)
	}
	return out
}

// rangeAilleurs : la boite contient du nouveau, ou a deplace quelque chose.
// De simples effacements n'en sont pas : la synchro les repare.
func rangeAilleurs(connu, boite []noeud) bool {
	avant := places(connu, "", map[string]string{})
	for u, parent := range places(boite, "", map[string]string{}) {
		if p, ok := avant[u]; !ok || p != parent {
			return true
		}
	}
	return false
}

// reprendreBoite : si une autre application a ajoute ou deplace du contenu, son arbre devient la base. Les ajouts
// en attente sont conserves ; les autres editions non synchronisees sont
// abandonnees (copie gardee a cote du travail).
func (a *App) reprendreBoite(mac string, reel []*playlist.Node) (bool, error) {
	cache := lireArbreNoeuds(ficArbre(mac))
	if len(cache) == 0 || !rangeAilleurs(cache, versNoeuds(reel)) {
		return false, nil
	}
	memoriserEffacement(mac, reel) // ce qui manque reste recuperable
	base := []noeud{}
	for _, n := range versNoeuds(reel) {
		if !playlist.EstCategorieSysteme(texte(n, "title")) {
			if _, ok := n["child"]; !ok {
				n["child"] = []noeud{}
			}
			base = append(base, n)
		}
	}
	if ancien, err := store.Load(ficTravail(mac)); err == nil {
		if err := store.Save(dirTravailBoite(mac)+"/abandonne-"+time.Now().Format("20060102-150405")+".json", ancien); err != nil {
			return false, errDetail("err_export_arbre", err)
		}
		ajouts := 0
		base = completer(base, lireArbreNoeuds(ficTravail(mac)), func(f noeud, _ bool) noeud {
			if !vrai(f, "_new") {
				return nil
			}
			ajouts++
			return f
		})
		if ajouts == 0 {
			store.Remove(ficTravail(mac))
		} else {
			d, err := json.Marshal(base)
			if err != nil {
				return false, errDetail("err_serialisation", err)
			}
			if err := store.Save(ficTravail(mac), d); err != nil {
				return false, errDetail("err_export_arbre", err)
			}
		}
	}
	d, err := json.MarshalIndent(reel, "", "  ")
	if err != nil {
		return false, errDetail("err_serialisation", err)
	}
	if err := store.Save(ficArbre(mac), d); err != nil {
		return false, errDetail("err_export_arbre", err)
	}
	_ = store.Remove(ficVerificationMedias(mac))
	return true, nil
}

// relireBoite lit la playlist, reprend l'arbre de la boite s'il a change et
// rapatrie les illustrations inconnues.
func (a *App) relireBoite(c *device.Client, mac string) error {
	items, _, err := a.lirePlaylistBoite(c)
	if err != nil {
		return err
	}
	reel, err := playlist.BuildTree(items)
	if err != nil {
		return err
	}
	change, err := a.reprendreBoite(mac, reel)
	if change {
		a.cacherImagesArbre(c, reel, mac)
		a.emit(evtBoiteRelue, mac)
	}
	return err
}
