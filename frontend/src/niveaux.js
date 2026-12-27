// Classement "a un niveau" / "a deux niveaux", comme l'application Merlin.
// A un niveau, les histoires sont directement sous leur categorie ; la memoire
// garde les dossiers retires pour pouvoir les remettre. Fonctions pures sur
// l'arbre de travail (noeuds { uuid, title, child, _new, _rem, ... }).

const conteneur = (n) => Array.isArray(n.child);

function tousLes(noeuds, out = []) {
  for (const n of noeuds) { out.push(n); if (conteneur(n)) tousLes(n.child, out); }
  return out;
}

// aplatir remonte les histoires des dossiers sous leur categorie. imageDe(noeud)
// rend l'illustration du dossier (data URL ou ''). Renvoie vrai si modifie.
export async function aplatir(arbre, memoire, imageDe) {
  let modifie = false;
  for (const cat of arbre) {
    if (!conteneur(cat) || cat.webradio) continue;
    const plat = [];
    const vider = async (liste, parent, retire) => {
      for (let i = 0; i < liste.length; i++) {
        const n = liste[i];
        if (!conteneur(n) || n.webradio) {
          if (retire) n._rem = true;
          plat.push(n);
          continue;
        }
        modifie = true;
        const retireIci = retire || !!n._rem;
        let fiche = null;
        if (!retireIci) {
          fiche = memoire.find((d) => d.node.uuid === n.uuid);
          if (!fiche) {
            const { child, _new, _open, _editing, ...node } = n;
            fiche = { parent, rang: i, node, feuilles: [] };
            const img = await imageDe(n);
            if (img) fiche.node._img = img;
            memoire.push(fiche);
          }
          for (const c of n.child) if (!conteneur(c) && !fiche.feuilles.includes(c.uuid)) fiche.feuilles.push(c.uuid);
        }
        await vider(n.child, n.uuid, retireIci);
      }
    };
    await vider(cat.child, cat.uuid, false);
    cat.child = plat;
  }
  return modifie;
}

// retablir recree les dossiers memorises et y range leurs histoires. La memoire
// est dans l'ordre parent avant enfant. Renvoie vrai si modifie.
export function retablir(arbre, memoire, surBoite = new Set()) {
  let modifie = false;
  const crees = [];
  for (const fiche of memoire) {
    const parent = tousLes(arbre).find((n) => n.uuid === fiche.parent && conteneur(n));
    if (!parent) continue;
    // A un niveau, les histoires du dossier sont directement sous la categorie.
    const cat = arbre.find((c) => conteneur(c) && tousLes([c]).includes(parent));
    let dossier = parent.child.find((n) => n.uuid === fiche.node.uuid);
    if (!dossier) {
      dossier = { ...fiche.node, child: [], _dossier: true };
      // Neuf seulement s'il n'est plus sur la boite : sinon sa corbeille doit le
      // retirer avec ses histoires, et non les remonter.
      if (!surBoite.has(dossier.uuid)) dossier._new = true;
      parent.child.splice(Math.min(fiche.rang, parent.child.length), 0, dossier);
      crees.push([parent, dossier]);
    }
    for (const uuid of fiche.feuilles) {
      // Cherchee dans la categorie d'origine seulement : une histoire deplacee
      // ailleurs depuis reste ou elle est.
      const i = cat.child.findIndex((n) => n.uuid === uuid && !conteneur(n));
      if (i >= 0) { dossier.child.push(...cat.child.splice(i, 1)); modifie = true; }
    }
  }
  for (const [parent, d] of crees.reverse()) {
    if (!d.child.length) parent.child.splice(parent.child.indexOf(d), 1);
  }
  return modifie;
}

// categorieDe : categorie d'un dossier memorise (pour y ajouter d'autres episodes).
export function categorieDe(memoire, uuid) {
  let fiche = memoire.find((d) => d.node.uuid === uuid);
  if (!fiche) return null;
  let parent = fiche.parent;
  while ((fiche = memoire.find((d) => d.node.uuid === parent))) parent = fiche.parent;
  return parent;
}
