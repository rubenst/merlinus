package app

import "testing"

// Des histoires sorties de leur dossier ne sont pas des histoires effacees.
func TestCompleterHistoiresDeplacees(t *testing.T) {
	cible := []noeud{{"uuid": "c", "title": "Cat", "child": []noeud{{"uuid": "h", "title": "H"}}}}
	source := []noeud{{"uuid": "c", "title": "Cat", "child": []noeud{
		{"uuid": "d", "title": "Dossier", "child": []noeud{{"uuid": "h", "title": "H"}}},
	}}}
	manquantes := 0
	out := completer(cible, source, func(f noeud, _ bool) noeud { manquantes++; return f })
	if manquantes != 0 || len(enfants(out[0])) != 1 {
		t.Fatalf("manquantes %d, arbre %v", manquantes, out)
	}
}
