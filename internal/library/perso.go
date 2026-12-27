package library

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/louis49/merlinus/internal/itunes"
	"github.com/louis49/merlinus/internal/store"
)

// ImportPerso decrit un audio local importe dans la bibliotheque.
type ImportPerso struct {
	UUID          string
	Ext           string // extension du media stocke : "mp3" ou "aac"
	Titre         string // depuis les tags, sinon nom de fichier
	CoverPresente bool   // une illustration a ete extraite du fichier
	Taille        int64  // octets du media stocke (apres remux eventuel)
}

// ImporterAudioLocal copie un fichier audio local dans la bibliotheque
// (media-<uuid>.<ext>), en le ramenant a un format lisible par la boite (mp3 tel
// quel, m4a remuxe en aac). Il extrait au mieux titre + cover embarquee. L'uuid
// est deterministe (sha du contenu original) : reimporter le meme fichier ne
// cree pas de doublon. La cover, si presente, est stockee en media-<uuid>.jpg.
func ImporterAudioLocal(chemin string) (ImportPerso, error) {
	data, err := os.ReadFile(chemin)
	if err != nil {
		return ImportPerso{}, err
	}
	if len(data) < 1024 {
		return ImportPerso{}, fmt.Errorf("fichier audio vide ou tronque (%d octets)", len(data))
	}
	uuid := uuidPerso(data)

	// sniff par extension du chemin (ct vide) : mp3 passe-plat, m4a -> aac.
	ext, media, err := normaliserAudio(chemin, "", data)
	if err != nil {
		return ImportPerso{}, err
	}
	return enregistrerPerso(chemin, uuid, ext, media, data)
}

// enregistrerPerso range l'audio prepare et tire titre et cover de l'original.
func enregistrerPerso(chemin, uuid, ext string, media, data []byte) (ImportPerso, error) {
	if err := store.Save(CheminAudio(uuid, ext), media); err != nil {
		return ImportPerso{}, err
	}

	titre, cover := lireTags(strings.ToLower(filepath.Ext(chemin)), data)
	if strings.TrimSpace(titre) == "" {
		base := filepath.Base(chemin)
		titre = strings.TrimSuffix(base, filepath.Ext(base))
	}
	coverPresente := false
	if len(cover) > 0 {
		if jpg, e := JPEG128FromBytes(cover); e == nil {
			if store.Save(CheminIllustration(uuid), jpg) == nil {
				coverPresente = true
			}
		}
	}
	taille, _ := store.Size(CheminAudio(uuid, ext))
	return ImportPerso{UUID: uuid, Ext: ext, Titre: strings.TrimSpace(titre), CoverPresente: coverPresente, Taille: taille}, nil
}

func uuidPerso(data []byte) string {
	return itunes.UUIDDeterministe("perso:" + fmt.Sprintf("%x", sha256.Sum256(data)))
}

// UUIDAudioLocal donne l'uuid qu'aurait ce fichier s'il etait importe, sans
// rien ecrire : sert a reperer un fichier deja present.
func UUIDAudioLocal(chemin string) (string, error) {
	data, err := os.ReadFile(chemin)
	if err != nil {
		return "", err
	}
	return uuidPerso(data), nil
}

// SupprimerMedia retire de la bibliotheque l'audio (mp3/aac) et l'illustration
// d'un uuid. Sans effet si les fichiers sont absents.
func SupprimerMedia(uuid string) error {
	return errors.Join(
		store.Remove(CheminAudio(uuid, "mp3")),
		store.Remove(CheminAudio(uuid, "aac")),
		store.Remove(CheminIllustration(uuid)),
	)
}

// DefinirIllustration stocke une illustration (deja en octets image) pour un
// uuid, redimensionnee au format boite. Remplace une cover extraite.
func DefinirIllustration(uuid string, image []byte) error {
	jpg, err := JPEG128FromBytes(image)
	if err != nil {
		return err
	}
	return store.Save(CheminIllustration(uuid), jpg)
}

// IllustrationJPEG renvoie l'illustration stockee d'un uuid (media-<uuid>.jpg),
// ou nil si absente.
func IllustrationJPEG(uuid string) []byte {
	d, err := store.Load(CheminIllustration(uuid))
	if err != nil {
		return nil
	}
	return d
}

// ConversionDisponible indique si la reduction de debit est possible : elle
// s'appuie sur afconvert, livre avec macOS.
func ConversionDisponible() bool {
	_, err := exec.LookPath("afconvert")
	return runtime.GOOS == "darwin" && err == nil
}

// UUIDAudioReduit : uuid d'un fichier importe en reduisant a ce debit.
func UUIDAudioReduit(chemin string, debit int) (string, error) {
	data, err := os.ReadFile(chemin)
	if err != nil {
		return "", err
	}
	return uuidReduit(data, debit), nil
}

func uuidReduit(data []byte, debit int) string {
	return itunes.UUIDDeterministe(fmt.Sprintf("perso:%x:aac%d", sha256.Sum256(data), debit))
}

// ImporterAudioReduit importe un audio reencode en AAC au debit donne (bit/s),
// en 44,1 kHz. Si le resultat n'est pas plus petit qu'un original lisible par la
// boite, l'original est importe tel quel.
func ImporterAudioReduit(chemin string, debit int) (ImportPerso, error) {
	if !ConversionDisponible() {
		return ImportPerso{}, errors.New("conversion disponible sur Mac seulement")
	}
	data, err := os.ReadFile(chemin)
	if err != nil {
		return ImportPerso{}, err
	}
	dossier, err := os.MkdirTemp("", "merlinus-conv-")
	if err != nil {
		return ImportPerso{}, err
	}
	defer os.RemoveAll(dossier)
	sortie := filepath.Join(dossier, "sortie.aac")
	absolu, err := filepath.Abs(chemin)
	if err != nil {
		return ImportPerso{}, err
	}
	if msg, err := exec.Command("afconvert", absolu, sortie, "-f", "adts", "-d", "aac@44100", "-b", strconv.Itoa(debit)).CombinedOutput(); err != nil {
		return ImportPerso{}, fmt.Errorf("conversion impossible : %s", strings.TrimSpace(string(msg)))
	}
	media, err := os.ReadFile(sortie)
	if err != nil {
		return ImportPerso{}, err
	}
	if _, _, err := normaliserAudio(chemin, "", data); err == nil && len(media) >= len(data) {
		return ImporterAudioLocal(chemin)
	}
	return enregistrerPerso(chemin, uuidReduit(data, debit), "aac", media, data)
}
