package app

import (
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/louis49/merlinus/internal/library"
	"github.com/louis49/merlinus/internal/store"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/text/unicode/norm"
)

const ficPerso = "travail/perso.json"

// HistoirePerso : une histoire importee par l'utilisateur, independante de toute
// boite (perso.json n'est pas indexe par MAC). L'audio et l'illustration vivent
// dans la bibliotheque partagee : media-<uuid>.<ext> et media-<uuid>.jpg.
type HistoirePerso struct {
	UUID   string `json:"uuid"`
	Titre  string `json:"titre"`
	Ext    string `json:"ext"`              // "mp3" ou "aac"
	Taille int64  `json:"taille"`           // octets du media stocke
	Cover  bool   `json:"cover"`            // illustration presente
	Groupe string `json:"groupe,omitempty"` // classement libre, local a ce Mac
	Ajout  int64  `json:"ajout"`            // horodatage unix
	Duree  int    `json:"duree"`            // secondes, 0 si inconnue (calcule, non persiste)
	Img    string `json:"img,omitempty"`    // data URL de l'illustration (calcule, non persiste)
	// Referencee : l'histoire est presente dans l'arbre de travail d'une boite
	// (calcule, non persiste). Quand vrai, la suppression est interdite.
	Referencee bool `json:"referencee"`
	// Deja et Semblable ne valent que pour le retour d'un import : le meme
	// fichier etait deja la (rien n'a ete ecrit), ou un autre fichier porte le
	// meme titre (uuid de celui-ci).
	Deja      bool   `json:"deja,omitempty"`
	Semblable string `json:"semblable,omitempty"`
	Gain      int64  `json:"gain,omitempty"` // octets economises par la reduction
}

var reCopie = regexp.MustCompile(`( \(\d+\)| copie( \d+)?| copy( \d+)?)+$`)

// cleTitre rapproche deux titres malgre la casse, les accents, la ponctuation et
// les suffixes de copie ("(1)", "copie").
func cleTitre(titre string) string {
	s := reCopie.ReplaceAllString(strings.ToLower(strings.TrimSpace(titre)), "")
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// persoReferencees collecte les uuids d'histoires presentes sur une boite (arbre
// relu), en attente d'envoi (travail) ou recuperables (reference), pour
// interdire leur suppression de la bibliotheque.
func (a *App) persoReferencees() map[string]bool {
	ref := map[string]bool{}
	var fichiers []string
	for _, mac := range store.SousDossiers("travail/boites") {
		fichiers = append(fichiers, ficTravail(mac))
	}
	for _, mac := range store.SousDossiers("cache/boites") {
		fichiers = append(fichiers, ficArbre(mac), ficReference(mac))
	}
	for _, f := range fichiers {
		data, err := store.Load(f)
		if err != nil {
			continue
		}
		var arbre []wNode
		if json.Unmarshal(data, &arbre) != nil {
			continue
		}
		for _, w := range arbre {
			feuillesSous(w, ref)
		}
	}
	return ref
}

func (a *App) lirePerso() []HistoirePerso {
	var l []HistoirePerso
	if d, e := store.Load(ficPerso); e == nil {
		_ = json.Unmarshal(d, &l)
	}
	return l
}

func (a *App) ecrirePerso(l []HistoirePerso) {
	if d, e := json.Marshal(l); e == nil {
		_ = store.Save(ficPerso, d)
	}
}

// imgDataURL renvoie l'illustration d'un uuid en data URL, ou "" si absente.
func imgDataURL(uuid string) string {
	jpg := library.IllustrationJPEG(uuid)
	if len(jpg) == 0 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg)
}

// ListerHistoiresPerso renvoie les histoires importees, illustration incluse.
func (a *App) ListerHistoiresPerso() []HistoirePerso {
	l := a.lirePerso()
	ref := a.persoReferencees()
	for i := range l {
		l[i].Img = imgDataURL(l[i].UUID)
		l[i].Duree = library.DureeAudio(l[i].UUID)
		l[i].Referencee = ref[l[i].UUID]
	}
	if l == nil {
		l = []HistoirePerso{}
	}
	return l
}

// ImporterHistoirePerso ouvre un selecteur de fichiers natif (selection
// MULTIPLE), importe chaque audio choisi et l'ajoute au registre. Renvoie la
// liste des histoires importees (vide si annulation). Une erreur n'est remontee
// que si aucun fichier n'a pu etre importe.
func (a *App) ImporterHistoirePerso() ([]HistoirePerso, error) {
	chemins, err := wailsruntime.OpenMultipleFilesDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Choisir un ou plusieurs fichiers audio",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Audio (mp3, m4a, aac)", Pattern: "*.mp3;*.m4a;*.aac;*.mp4"},
		},
	})
	if err != nil {
		return nil, err
	}
	out := []HistoirePerso{}
	var dernErr error
	for _, c := range chemins {
		h, e := a.importerChemin(c)
		if e != nil {
			dernErr = e
			continue
		}
		out = append(out, h)
	}
	if len(out) == 0 && dernErr != nil {
		return nil, dernErr
	}
	return out, nil
}

// importerChemin importe un fichier audio local (chemin absolu) dans la
// bibliotheque et le registre perso. Dedup par uuid (meme contenu) : met a jour
// l'entree existante en conservant sa date. Partage par le dialogue et le drop.
func (a *App) importerChemin(chemin string) (HistoirePerso, error) {
	return a.importer(chemin, 0)
}

// ConversionDisponible : la reduction de debit a l'import est-elle possible ?
func (a *App) ConversionDisponible() bool { return library.ConversionDisponible() }

// ImporterHistoirePersoReduit : comme ImporterHistoirePerso, en reencodant a
// kbps kilobits par seconde (48 a 160).
func (a *App) ImporterHistoirePersoReduit(kbps int) ([]HistoirePerso, error) {
	debit := min(max(kbps, 48), 160) * 1000
	chemins, err := wailsruntime.OpenMultipleFilesDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Choisir les fichiers audio à réduire",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Audio (mp3, m4a, aac, wav, aiff, flac)", Pattern: "*.mp3;*.m4a;*.aac;*.mp4;*.wav;*.aif;*.aiff;*.flac"},
		},
	})
	if err != nil {
		return nil, err
	}
	out := []HistoirePerso{}
	var dernErr error
	for _, c := range chemins {
		h, e := a.importer(c, debit)
		if e != nil {
			dernErr = e
			continue
		}
		out = append(out, h)
	}
	if len(out) == 0 && dernErr != nil {
		return nil, dernErr
	}
	return out, nil
}

// importer : debit 0 garde l'audio tel quel, sinon le reencode.
func (a *App) importer(chemin string, debit int) (HistoirePerso, error) {
	// Meme fichier deja la et son audio intact : on ne touche a rien, pour
	// garder le titre, l'illustration et le dossier choisis par l'utilisateur.
	identifier := library.UUIDAudioLocal
	if debit > 0 {
		identifier = func(c string) (string, error) { return library.UUIDAudioReduit(c, debit) }
	}
	if uuid, err := identifier(chemin); err == nil {
		for _, h := range a.lirePerso() {
			if h.UUID == uuid && library.ExtensionAudio(uuid) != "" {
				h.Img, h.Deja = imgDataURL(uuid), true
				return h, nil
			}
		}
	}
	var imp library.ImportPerso
	var err error
	if debit > 0 {
		imp, err = library.ImporterAudioReduit(chemin, debit)
	} else {
		imp, err = library.ImporterAudioLocal(chemin)
	}
	if err != nil {
		return HistoirePerso{}, err
	}
	a.muPerso.Lock()
	l := a.lirePerso()
	h := HistoirePerso{UUID: imp.UUID, Titre: imp.Titre, Ext: imp.Ext, Taille: imp.Taille, Cover: imp.CoverPresente, Ajout: time.Now().Unix()}
	remplace := false
	for i := range l {
		if l[i].UUID == imp.UUID {
			h.Ajout, h.Groupe = l[i].Ajout, l[i].Groupe
			l[i] = h
			remplace = true
			break
		}
	}
	semblable := ""
	if !remplace {
		if cle := cleTitre(h.Titre); cle != "" {
			for _, autre := range l {
				if cleTitre(autre.Titre) == cle {
					semblable = autre.UUID
					break
				}
			}
		}
		l = append(l, h)
	}
	a.ecrirePerso(l)
	a.muPerso.Unlock()
	h.Img, h.Semblable = imgDataURL(h.UUID), semblable
	if debit > 0 {
		if info, e := os.Stat(chemin); e == nil && info.Size() > h.Taille {
			h.Gain = info.Size() - h.Taille
		}
	}
	return h, nil
}

// extAudioPerso indique si le chemin a une extension audio supportee.
func extAudioPerso(chemin string) bool {
	switch strings.ToLower(filepath.Ext(chemin)) {
	case ".mp3", ".m4a", ".aac", ".mp4":
		return true
	}
	return false
}

// deplierDossiers remplace chaque dossier par les audios qu'il contient, et
// donne pour chacun le groupe a lui attribuer.
func deplierDossiers(chemins []string) ([]string, map[string]string) {
	out := []string{}
	groupes := map[string]string{}
	for _, racine := range chemins {
		if info, err := os.Stat(racine); err != nil || !info.IsDir() {
			out = append(out, racine)
			continue
		}
		parent := filepath.Dir(racine)
		_ = filepath.WalkDir(racine, func(c string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if c != racine && strings.HasPrefix(d.Name(), ".") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type().IsRegular() && extAudioPerso(c) {
				rel, e := filepath.Rel(parent, filepath.Dir(c))
				if e == nil {
					out = append(out, c)
					groupes[c] = normaliserGroupe(filepath.ToSlash(rel))
				}
			}
			return nil
		})
	}
	return out, groupes
}

// onFileDrop : fichiers laches sur la zone "Mes histoires" (Wails renvoie les
// chemins absolus). Importe les fichiers audio, ignore le reste, et notifie le
// frontend (rafraichissement de la liste). Non bloquant pour l'IHM.
func (a *App) onFileDrop(x, y int, chemins []string) {
	n := 0
	var dernErr string
	doublons := []HistoirePerso{}
	// Dossiers laches : chaque nouveau fichier retient son dossier d'origine
	// (deux niveaux au plus, comme dans "Mes histoires").
	ranger := map[string]string{}
	chemins, origine := deplierDossiers(chemins)
	for _, c := range chemins {
		if !extAudioPerso(c) {
			continue
		}
		h, err := a.importerChemin(c)
		if err != nil {
			dernErr = err.Error()
			continue
		}
		if h.Deja || h.Semblable != "" {
			h.Img = ""
			doublons = append(doublons, h)
		}
		if g := origine[c]; g != "" && !h.Deja {
			ranger[h.UUID] = g
		}
		n++
	}
	wailsruntime.EventsEmit(a.ctx, "perso:depose", map[string]any{"importes": n, "erreur": dernErr, "x": x, "y": y, "doublons": doublons, "ranger": ranger})
}

// RenommerHistoirePerso change le titre d'une histoire perso. Titre vide ignore.
func (a *App) RenommerHistoirePerso(uuid, titre string) {
	titre = strings.TrimSpace(titre)
	if uuidMediaValide(uuid) != nil || titre == "" {
		return
	}
	a.muPerso.Lock()
	defer a.muPerso.Unlock()
	l := a.lirePerso()
	for i := range l {
		if l[i].UUID == uuid {
			l[i].Titre = titre
			a.ecrirePerso(l)
			return
		}
	}
}

// DefinirGroupePerso range une histoire dans un groupe (vide : aucun).
func (a *App) DefinirGroupePerso(uuid, groupe string) {
	groupe = normaliserGroupe(groupe)
	a.muPerso.Lock()
	defer a.muPerso.Unlock()
	l := a.lirePerso()
	for i := range l {
		if l[i].UUID == uuid {
			l[i].Groupe = groupe
			a.ecrirePerso(l)
			return
		}
	}
}

// normaliserGroupe : "Groupe" ou "Groupe / Sous-groupe" (deux niveaux au plus,
// 40 caracteres chacun).
func normaliserGroupe(s string) string {
	parts := []string{}
	for _, p := range strings.Split(s, "/") {
		if r := []rune(strings.TrimSpace(p)); len(r) > 0 && len(parts) < 2 {
			parts = append(parts, strings.TrimSpace(string(r[:min(len(r), 40)])))
		}
	}
	return strings.Join(parts, " / ")
}

// SupprimerHistoirePerso retire une histoire du registre et de la bibliotheque.
func (a *App) SupprimerHistoirePerso(uuid string) error {
	if err := uuidMediaValide(uuid); err != nil {
		return err
	}
	// Garde-fou : une histoire encore dans l'arbre d'une boite ne peut pas etre
	// supprimee (sinon media manquant a la publication). L'IHM grise deja le
	// bouton ; ceci couvre les autres appels.
	if a.persoReferencees()[uuid] {
		return errIHM("err_perso_referencee")
	}
	a.muPerso.Lock()
	defer a.muPerso.Unlock()
	// Medias d'abord : si un fichier resiste (verrou Windows durable), l'histoire
	// reste au registre et l'utilisateur peut reessayer, sans fichier fantome.
	if err := library.SupprimerMedia(uuid); err != nil {
		return errDetail("err_perso_suppression", err)
	}
	l := a.lirePerso()
	out := make([]HistoirePerso, 0, len(l))
	for _, h := range l {
		if h.UUID != uuid {
			out = append(out, h)
		}
	}
	a.ecrirePerso(out)
	return nil
}

// DefinirIllustrationPerso remplace l'illustration d'une histoire par l'image
// fournie en data URL (issue du picker ou d'un import).
func (a *App) DefinirIllustrationPerso(uuid, dataURL string) error {
	if err := uuidMediaValide(uuid); err != nil {
		return err
	}
	raw, err := library.DecoderDataURL(dataURL)
	if err != nil {
		return err
	}
	if err := library.DefinirIllustration(uuid, raw); err != nil {
		return err
	}
	a.muPerso.Lock()
	defer a.muPerso.Unlock()
	l := a.lirePerso()
	for i := range l {
		if l[i].UUID == uuid {
			l[i].Cover = true
			a.ecrirePerso(l)
			break
		}
	}
	return nil
}
