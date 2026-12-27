package soundcarrot

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// plier met en minuscules et retire les accents.
func plier(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// motSlug imite les adresses de SoundCarrot, ou une lettre accentuee devient
// un tiret ("día" -> "d-a").
func motSlug(mot string) string {
	var b strings.Builder
	for _, r := range mot {
		if r < 128 {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

var motsVides = map[string]bool{"de": true, "la": true, "el": true, "los": true, "las": true, "un": true, "una": true,
	"en": true, "del": true, "le": true, "les": true, "des": true, "du": true, "une": true, "et": true}

// Mots decoupe une recherche en mots utiles.
func Mots(terme string) []string {
	out := []string{}
	for _, m := range strings.FieldsFunc(strings.ToLower(terme), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}) {
		if len([]rune(m)) >= 2 && !motsVides[m] {
			out = append(out, m)
		}
	}
	return out
}

// Chercher renvoie les emissions dont le titre ou la description contient tous
// les mots, celles dont le titre correspond en premier.
func Chercher(shows []Show, mots []string) []Show {
	if len(mots) == 0 {
		return nil
	}
	parTitre, parDesc := []Show{}, []Show{}
	for _, s := range shows {
		titre := plier(s.Titre)
		tout := titre + " " + plier(s.Desc+" "+s.Auteur)
		if contientTous(titre, mots) {
			parTitre = append(parTitre, s)
		} else if contientTous(tout, mots) {
			parDesc = append(parDesc, s)
		}
	}
	return append(parTitre, parDesc...)
}

// TitreContient : le titre de l'emission contient-il tous les mots ?
func TitreContient(s Show, mots []string) bool { return contientTous(plier(s.Titre), mots) }

func contientTous(texte string, mots []string) bool {
	for _, m := range mots {
		if !strings.Contains(texte, plier(m)) {
			return false
		}
	}
	return true
}

// ChercherEpisodes renvoie, par emission hors de "deja", le premier episode
// dont l'adresse contient tous les mots.
func ChercherEpisodes(eps []Episode, mots []string, deja map[string]bool) []Episode {
	out := []Episode{}
	if len(mots) == 0 {
		return out
	}
	vus := map[string]bool{}
	for _, e := range eps {
		if deja[e.Cle] || vus[e.Cle] {
			continue
		}
		ok := true
		for _, m := range mots {
			if !strings.Contains(e.Slug, plier(m)) && !strings.Contains(e.Slug, motSlug(m)) {
				ok = false
				break
			}
		}
		if ok {
			vus[e.Cle] = true
			out = append(out, e)
		}
	}
	return out
}
