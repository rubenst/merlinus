package app

import "github.com/louis49/merlinus/internal/store"

// Images choisies pour les dossiers de "Mes histoires" (groupe -> data URL).
const ficImagesDossiers = "travail/dossiers-perso.json"

// LireImagesDossiers renvoie le JSON des images choisies, "{}" si aucune.
func (a *App) LireImagesDossiers() string {
	d, err := store.Load(ficImagesDossiers)
	if err != nil {
		return "{}"
	}
	return string(d)
}

// EnregistrerImagesDossiers persiste le JSON fourni par l'IHM.
func (a *App) EnregistrerImagesDossiers(images string) error {
	return store.Save(ficImagesDossiers, []byte(images))
}
