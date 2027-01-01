// Vue "Contenu par categorie" de la boite : arbre reel sur 3 niveaux
// (Categorie -> Serie -> Histoire), replicable/depliable, avec marquage
// "a retirer" (cascade des conteneurs vers leurs enfants) et compteurs.
//
// Phase 1 : lecture + retraits. Les operations renommer/creer/deplacer/illustrer
// viendront ensuite. Aucune publication : on edite un plan cote front.

import { t, plur } from './i18n.js';
import { genererIllustration, ICONE_DEFAUT, COULEUR_DEFAUT } from './illustration-cat.js';
import { ouvrirEditeurIllustration } from './editeur-illustration.js';
import { esc, escAttr, icone, PAL, msgErreur } from './composants.js';
import { fmtOctets } from './format.js';
import { RadiosDisponibles } from '../wailsjs/go/app/App';

// Limite de titre constatee en V3 : troncature a 63 octets (UTF-8, donc un
// caractere accentue compte double). On tronque sur les frontieres de code point.
const MAX_OCTETS_TITRE = 63;
function tronquerOctets(s, max) {
  s = String(s || '');
  const enc = new TextEncoder();
  if (enc.encode(s).length <= max) return s;
  let out = '';
  for (const ch of s) { if (enc.encode(out + ch).length > max) break; out += ch; }
  return out;
}
// UUID v4 canonique : la publication refuse tout autre format (un UUID non
// canonique serait encode comme la racine). randomUUID n'existe qu'en contexte
// sur ; getRandomValues, disponible partout, sert de repli.
export function uuidV4() {
  try { if (crypto && crypto.randomUUID) return crypto.randomUUID(); } catch (_) { /* contexte non sûr */ }
  const b = crypto.getRandomValues(new Uint8Array(16));
  b[6] = (b[6] & 0x0f) | 0x40;
  b[8] = (b[8] & 0x3f) | 0x80;
  const h = Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');
  return h.slice(0, 8) + '-' + h.slice(8, 12) + '-' + h.slice(12, 16) + '-' + h.slice(16, 20) + '-' + h.slice(20);
}


// Palette de dégradés pour les illustrations auto-générées (catégories/séries).
function hash(s) { let h = 0; for (const c of String(s || '?')) h = (h * 31 + c.charCodeAt(0)) >>> 0; return h; }
function gradTitre(s) { const p = PAL[hash(s) % PAL.length]; return 'linear-gradient(140deg,' + p[0] + ',' + p[1] + ')'; }
function initiale(s) { const m = String(s || '?').trim(); return (m ? m[0] : '?').toUpperCase(); }

function estConteneur(n) { return Array.isArray(n.child); }
function titre(n) { return n._titre != null ? n._titre : (n.title || ''); }
function compterAudios(n) {
  if (!estConteneur(n)) return 1;
  let c = 0; for (const x of n.child) c += compterAudios(x); return c;
}

// compterEtat compte les feuilles (histoires) sous n qui portent le drapeau `cle`
// (_new / _rem), en tenant compte de la cascade (un conteneur marque propage a
// toutes ses feuilles).
function compterEtat(n, cle, anc) {
  const marque = anc || !!n[cle];
  if (!estConteneur(n)) return marque ? 1 : 0;
  let c = 0; // Un dossier neuf ne rend pas "nouvelles" les histoires deja sur la boite qu'on y range.
  for (const x of n.child) c += compterEtat(x, cle, cle === '_rem' && marque); return c;
}

// tagsConteneur : pastilles agregees d'une categorie / serie -> nombre d'histoires
// nouvelles ("X nouvelle(s)", vert) et a supprimer ("Y a supprimer", rouge).
function tagsConteneur(node) {
  const nbNew = compterEtat(node, '_new', false);
  const nbRem = compterEtat(node, '_rem', false);
  let h = '';
  if (nbNew > 0) h += '<span class="bt-badge neuf">' + plur(nbNew, 'ihm_arbre_neuf_un', 'ihm_arbre_neuf_n') + '</span>';
  else if (node._new) h += '<span class="bt-badge neuf">' + t('ihm_arbre_neuf') + '</span>'; // conteneur neuf encore vide
  if (nbRem > 0) h += '<span class="bt-badge rem">' + t('ihm_arbre_rem_n', { n: nbRem }) + '</span>';
  return h;
}

// fmtTaille formate un nombre d'octets : "Mo" au-dela de 1 Mo (1 decimale sous
// 10 Mo), "Ko" en dessous. Renvoie "" pour 0 (taille inconnue).
// Categorie (1), dossier (2), sous-dossier (3).
const NIVEAU_MAX_DOSSIER = 3;

// unNiveau : classement a un niveau (pas de bouton "nouveau dossier").
let unNiveau = false;

// creerVueArbre monte la vue dans host et gere l'interactivite.
// opts : { host, onChange? }
export function creerVueArbre(opts) {
  // Recherche : texte saisi (sans accents ni majuscules), '' = pas de filtre.
  let filtre = '';
  const normaliser = (s) => String(s || '').normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase().trim();
  const correspond = (n) => normaliser(titre(n)).includes(filtre);
  const visible = (n) => !filtre || correspond(n) || (estConteneur(n) && n.child.some(visible));
  const host = opts.host;
  let arbre = [];
  let tailles = {};                  // uuid -> octets (inventaire boite + ajouts en bibliotheque)
  let macBoite = '';                 // MAC de la boite active (URL des illustrations en cache)
  let creating = false;              // formulaire "nouvelle catégorie" ouvert ?
  const imagesEchec = new Set();     // uuids sans illustration en cache (évite de re-tenter)
  const choisis = new Set();          // noeuds selectionnes (objets de l'arbre)
  let annulation = null;              // dernier deplacement, annulable
  let favSet = new Set();            // uuids favoris (fav.bin, lecture seule) -> etoile
  // gen : incremente a chaque charger()/vide(). Une operation asynchrone (image,
  // radios) note gen au depart et abandonne si l'arbre a ete recharge entre-temps
  // (ajout catalogue, changement de boite) : elle modifierait l'ANCIEN arbre et
  // son onChange ecraserait le travail avec une copie perimee.
  let gen = 0;
  function etoileFav(u) { return (u && favSet.has(u)) ? '<span class="bt-fav" title="' + escAttr(t('ihm_fav_titre')) + '">♥</span>' : ''; }
  function appliquerImage(path, fichier) {
    if (!fichier || !fichier.type || !fichier.type.startsWith('image/')) return;
    const node = resoudre(path); if (!node) return;
    const g = gen;
    const r = new FileReader();
    r.onload = () => {
      if (g !== gen) return; // arbre recharge pendant la lecture
      node._img = r.result;
      delete node._gen; // une image importee remplace l'illustration generee
      if (opts.onChange) opts.onChange(); render();
    };
    r.readAsDataURL(fichier);
  }

  // Editeur d'illustration : composant reutilisable (editeur-illustration.js).
  async function ouvrirEditeur(path) {
    const node = resoudre(path); if (!node) return;
    const g = gen;
    const res = await ouvrirEditeurIllustration({
      nom: titre(node),
      valeur: node._gen ? { icone: node._gen.icone, couleur: node._gen.couleur } : {},
      hote: host.closest('.ihm-root') || document.body,
    });
    if (!res || g !== gen) return; // annulation, ou arbre recharge entre-temps
    if (res.gen) { node._gen = res.gen; node._img = res.image; }
    else { delete node._gen; node._img = res.image; } // image importee : plus de gen
    if (opts.onChange) opts.onChange();
    render();
  }
  // illustrerDefaut pose une illustration generee par defaut (picto + couleur
  // standard) sur un noeud qui n'en a pas, pour qu'un conteneur _new ait toujours
  // un _img (sinon la publication le refuse : illustration manquante). `_gen` est conserve
  // pour que le renommage regenere l'image.
  async function illustrerDefaut(node) {
    if (!node || node._img) return;
    node._gen = { icone: ICONE_DEFAUT, couleur: COULEUR_DEFAUT };
    try {
      node._img = await genererIllustration({ nom: titre(node), icone: ICONE_DEFAUT, couleur: COULEUR_DEFAUT });
    } catch (_) { /* illustration par defaut best-effort */ }
  }
  async function regenererImage(node) {
    if (!node || !node._gen) return;
    const g = gen;
    const img = await genererIllustration({ nom: titre(node), icone: node._gen.icone, couleur: node._gen.couleur });
    if (g !== gen) return; // arbre recharge pendant la generation
    node._img = img;
    if (opts.onChange) opts.onChange(); // persiste la nouvelle image (apres regen async)
    render();
  }

  // illustration : dégradé + initiale en fond, recouverts par l'image si dispo
  // (upload local _img, sinon image de la boîte en cache via boiteimg/<uuid>).
  // Pour les catégories (editable), l'illustration est cliquable et accepte le
  // dépôt d'un fichier image.
  function illustration(node, type, path, editable) {
    const uuid = node.uuid || '';
    const src = node._img || (uuid && macBoite && !imagesEchec.has(uuid) ? 'boiteimg/' + encodeURIComponent(macBoite) + '/' + encodeURIComponent(uuid) : '');
    // eager + decoding sync : l'arbre se re-rend en entier a chaque toggle ; en
    // lazy, l'image recreee se recharge avec un micro-delai pendant lequel le fond
    // (degrade + initiale) reapparait (scintillement). Les categories sont peu
    // nombreuses, le chargement immediat depuis le cache evite ce flash.
    const img = src ? '<img class="bt-illimg" loading="eager" decoding="sync" data-uuid="' + escAttr(uuid) + '" src="' + escAttr(src) + '" alt="">' : '';
    const attrs = editable ? ' data-act="illustrer" data-path="' + path + '" title="' + t('ihm_arbre_illustrer') + '"' : '';
    return '<span class="bt-ill ' + type + (editable ? ' editable' : '') + '"' + attrs + ' style="background:' + gradTitre(titre(node)) + '">'
      + '<span class="bt-ill-init">' + esc(initiale(titre(node))) + '</span>' + img
      + (editable ? '<span class="bt-ill-hint">✎</span>' : '')
      + '</span>';
  }
  function boutonRem(path, rem) {
    return '<button class="bt-del' + (rem ? ' on' : '') + '" data-act="rem" data-path="' + path + '" title="'
      + (rem ? t('ihm_arbre_annuler') : t('ihm_arbre_supprimer')) + '">'
      + (rem ? t('ihm_arbre_annuler') : icone('trash-2')) + '</button>';
  }
  function boutonRenommer(path) {
    return '<button class="bt-ren" data-act="renommer" data-path="' + path + '" title="' + t('ihm_arbre_renommer') + '" aria-label="' + t('ihm_arbre_renommer') + '">' + icone('pencil') + '</button>';
  }
  function boutonDossier(path) {
    return '<button class="bt-ren" data-act="dossier" data-path="' + path + '" title="' + escAttr(t('ihm_dossier_nouveau')) + '" aria-label="' + escAttr(t('ihm_dossier_nouveau')) + '">' + icone('folder-plus') + '</button>';
  }
  // Contrôle "nouvelle catégorie" : bouton, ou formulaire de saisie si ouvert.
  function controleCreer() {
    if (creating) {
      return '<div class="bt-creer-form"><input class="bt-input" id="btNouvelleCat" placeholder="' + t('ihm_arbre_creer_ph') + '" maxlength="63" autocomplete="off">'
        + '<button class="bt-ok" data-act="creer-ok" aria-label="' + t('ihm_arbre_valider') + '">✓</button>'
        + '<button class="bt-ok ghost" data-act="creer-annuler" aria-label="' + t('ihm_arbre_annuler') + '">✕</button></div>';
    }
    return '<button class="bt-creer" data-act="creer-ouvrir">＋ ' + t('ihm_arbre_creer') + '</button>';
  }
  // aDesRadios : l'arbre porte-t-il une branche webradio ACTIVE ? On ignore les
  // noeuds marques "a retirer" pour que le bouton reapparaisse quand l'utilisateur
  // a supprime les radios (il peut alors les re-ajouter).
  function aDesRadios() {
    let trouve = false;
    const walk = (ns) => {
      for (const n of ns) {
        if (n._rem) continue;
        if (n.webradio) { trouve = true; return; }
        if (estConteneur(n)) walk(n.child);
        if (trouve) return;
      }
    };
    walk(arbre);
    return trouve;
  }
  // ajouterRadios : recupere le catalogue (en ligne) et insere une branche
  // "Radio" (conteneur webradio + un dossier vide par station, UUID exact + logo).
  // Si une branche existe deja, elle est REMPLACEE par le catalogue complet
  // ("Restaurer les radios"), en gardant l'UUID et l'icone du conteneur.
  // Appelee depuis le panneau Radio de la vue Boite (btn = son bouton).
  async function ajouterRadios(btn) {
    if (!macBoite || btn.disabled) return;
    const prev = btn.textContent;
    const g = gen;
    btn.disabled = true;
    btn.textContent = '＋ ' + t('ihm_arbre_radios_chargement');
    try {
      const res = await RadiosDisponibles(macBoite);
      if (g !== gen) { btn.disabled = false; btn.textContent = prev; return; } // arbre recharge (autre boite, ajout catalogue)
      const stations = (res && res.stations) || [];
      if (!stations.length) throw new Error(t('ihm_arbre_radios_vide'));
      // Logo de station en bibliotheque (comme une serie) : affiche via boiteimg,
      // pousse a la publication. Sans logo, illustration generee (_img) plus bas.
      const avecLogo = new Set(stations.filter((r) => r.logo).map((r) => r.uuid));
      const enfants = stations.map((r) => ({ uuid: r.uuid, title: r.titre, child: [], _new: true }));
      // Conserver l'identite du conteneur "Radio" d'origine pour garder son icone :
      // UUID + logo (en bibliotheque) renvoyes par le backend (arbre reel
      // persiste), sinon un conteneur deja present dans l'arbre, sinon un nouvel UUID.
      const ancien = arbre.find((n) => n.webradio);
      const conteneur = {
        uuid: (res && res.conteneurUuid) || (ancien && ancien.uuid) || uuidV4(),
        title: t('ihm_arbre_radios_conteneur'),
        webradio: 1, _open: true, _new: true, child: enfants,
      };
      if (res && res.conteneurLogo && conteneur.uuid === res.conteneurUuid) avecLogo.add(conteneur.uuid);
      else if (ancien && ancien._img) conteneur._img = ancien._img;
      // On repart du catalogue courant : retirer toute branche webradio existante
      // (y compris l'ancienne) pour eviter les doublons.
      arbre = arbre.filter((n) => !n.webradio);
      arbre.push(conteneur);
      render();
      // Illustration par defaut pour les noeuds radio sans logo (logo station non
      // telecharge, ou conteneur sans logo) : evite un noeud _new sans jpg refuse
      // a la publication (illustration manquante).
      await Promise.all([conteneur, ...enfants].filter((n) => !n._img && !avecLogo.has(n.uuid)).map(illustrerDefaut));
      btn.disabled = false;
      btn.textContent = prev; // libelle recalcule par l'hote (onChange)
      if (g !== gen) return; // arbre recharge pendant les illustrations : branche abandonnee
      render();
      if (opts.onChange) opts.onChange();
    } catch (e) {
      btn.disabled = false;
      btn.textContent = prev;
      if (opts.onErreur) opts.onErreur(msgErreur(e));
    }
  }

  // tailleNoeud : octets d'une feuille (depuis `tailles`), ou somme cumulee d'un
  // conteneur (serie / categorie).
  function tailleNoeud(n) {
    if (!estConteneur(n)) return tailles[n.uuid] || 0;
    let s = 0; for (const c of n.child) s += tailleNoeud(c); return s;
  }
  function tailleSpan(n) { const o = tailleNoeud(n); return o > 0 ? '<span class="bt-taille">' + fmtOctets(o) + '</span>' : ''; }

  function renderNode(node, path, level, ancRem, sousRadio, sousTrouve) {
    // Sous un dossier dont le nom correspond, tout reste affiche. Les chemins
    // (index dans l'arbre) ne changent pas : retirer et renommer restent justes.
    if (filtre && !sousTrouve && !visible(node)) return '';
    const rem = ancRem || !!node._rem;
    const sel = choisis.has(node) ? ' choisi' : '';
    // Station radio : enfant d'un conteneur webradio. Rendu comme une histoire
    // (pas de chevron, pas de compteur, pas de depliage), mais on garde le grip
    // pour reordonner et le badge "nouvelle" si non synchronisee.
    if (sousRadio) {
      const dndH = ' data-dnd="' + path + '"';
      const gripH = '<span class="bt-grip" data-grip title="Réordonner" aria-hidden="true">⠿</span>';
      return '<div class="bt-node bt-hist bt-radio-sta' + (rem ? ' rem' : '') + sel + '"' + dndH + '>'
        + '<div class="bt-row">'
          + gripH
          + illustration(node, 'hist', path, false)
          + '<span class="bt-nom">' + esc(titre(node)) + '</span>'
          + (node._new ? '<span class="bt-badge neuf">' + t('ihm_arbre_neuf') + '</span>' : '')
          + (ancRem ? '<span class="bt-badge rem">' + t('ihm_arbre_a_retirer') + '</span>' : boutonRem(path, rem))
        + '</div></div>';
    }
    if (estConteneur(node)) {
      const type = level === 1 ? 'cat' : 'serie';
      const nb = compterAudios(node);
      const open = filtre ? true : !!node._open;
      const sousR = !!node.webradio; // les enfants sont des stations radio
      const enfants = open
        ? (node.child.length
          ? node.child.map((c, i) => renderNode(c, path + '.' + i, level + 1, rem, sousR, sousTrouve || (!!filtre && correspond(node)))).join('')
          : '<div class="bt-vide">' + t('ihm_arbre_cat_vide') + '</div>')
        : '';
      const milieu = node._editing
        ? '<input class="bt-input" data-input="' + path + '" value="' + escAttr(titre(node)) + '" maxlength="63" autocomplete="off">'
          + '<button class="bt-ok" data-act="renommer-ok" data-path="' + path + '">✓</button>'
          + '<button class="bt-ok ghost" data-act="renommer-annuler" data-path="' + path + '">✕</button>'
        : '<span class="bt-nom">' + esc(titre(node)) + '</span>'
          + tagsConteneur(node)
          + (node.webradio ? '' : '<span class="bt-cnt">' + plur(nb, 'ihm_arbre_hist_un', 'ihm_arbre_hist_n') + '</span>')
          + tailleSpan(node)
          + (!rem && !node.webradio && level < NIVEAU_MAX_DOSSIER && !unNiveau ? boutonDossier(path) : '')
          + (!ancRem && (level === 1 || !node.webradio) ? boutonRenommer(path) : '')
          + (ancRem ? '<span class="bt-badge rem">' + t('ihm_arbre_a_retirer') + '</span>' : boutonRem(path, rem));
      const dnd = ' data-dnd="' + path + '"';
      const grip = '<span class="bt-grip" data-grip title="' + escAttr(t('ihm_arbre_grip')) + '" aria-hidden="true">⠿</span>';
      return '<div class="bt-node bt-' + type + (rem ? ' rem' : '') + (open ? ' open' : '') + sel + '"' + dnd + '>'
        + '<div class="bt-row bt-clic" data-act="toggle" data-path="' + path + '" role="button" tabindex="0" aria-expanded="' + (open ? 'true' : 'false') + '">'
          + grip
          + '<span class="bt-chev" aria-hidden="true">▸</span>'
          + illustration(node, type, path, level === 1 || !node.webradio)
          + milieu
        + '</div>'
        + (open ? '<div class="bt-children">' + enfants + '</div>' : '')
      + '</div>';
    }
    // Audio = histoire (feuille). Une histoire DIRECTEMENT sous une categorie
    // (niveau 2, sans serie) est deplacable entre categories par drag&drop.
    const dndH = ' data-dnd="' + path + '"';
    const gripH = '<span class="bt-grip" data-grip title="' + escAttr(t('ihm_arbre_grip')) + '" aria-hidden="true">⠿</span>';
    return '<div class="bt-node bt-hist' + (rem ? ' rem' : '') + sel + '"' + dndH + '>'
      + '<div class="bt-row">'
        + gripH
        + illustration(node, 'hist', path, false)
        + '<span class="bt-nom">' + esc(titre(node)) + '</span>'
        + etoileFav(node.uuid)
        + (node._new ? '<span class="bt-badge neuf">' + t('ihm_arbre_neuf') + '</span>' : '')
        + tailleSpan(node)
        + (ancRem ? '<span class="bt-badge rem">' + t('ihm_arbre_a_retirer') + '</span>' : boutonRem(path, rem))
      + '</div></div>';
  }

  function render() {
    const cats = arbre.length
      ? arbre.map((c, i) => renderNode(c, String(i), 1, false)).join('')
        || '<div class="bt-empty">' + t('ihm_arbre_aucun') + '</div>'
      : '<div class="bt-empty">' + t('ihm_arbre_vide') + '</div>';
    // "Nouvelle catégorie", puis "Ajouter les radios" seulement si absentes.
    const info = annulation
      ? '<p class="count-note bt-annulation">' + esc(t('ihm_boite_deplaces', { n: annulation.nb, nom: annulation.nom || t('ihm_boite_racine') }))
        + ' <button type="button" class="lien" data-annuler-depl>' + esc(t('ihm_dossier_annuler')) + '</button></p>'
      : '';
    host.innerHTML = info + cats + (filtre ? '' : controleCreer());
    host.classList.toggle('bt-filtre', !!filtre);
    if (creating) { const inp = host.querySelector('#btNouvelleCat'); if (inp) inp.focus(); }
    // Image absente du cache -> on la mémorise et on retombe sur le dégradé.
    host.querySelectorAll('.bt-illimg').forEach((im) => im.addEventListener('error', () => {
      const u = im.getAttribute('data-uuid'); if (u) imagesEchec.add(u); im.remove();
    }));
  }

  function resoudre(path) {
    const parts = String(path).split('.');
    let n = arbre[+parts[0]];
    for (let i = 1; i < parts.length && n; i++) n = estConteneur(n) ? n.child[+parts[i]] : null;
    return n;
  }
  // Retire réellement un nœud de l'arbre de travail (utilisé pour les nœuds
  // _new : jamais synchronisés, leur suppression est immédiate).
  function supprimerParChemin(path) {
    const parts = String(path).split('.').map(Number);
    const index = parts[parts.length - 1];
    const node = resoudre(path); if (!node) return;
    // Histoires deja sur la boite rangees dans ce dossier neuf : elles ne
    // doivent pas disparaitre avec lui, elles remontent d'un niveau.
    const rescapes = estConteneur(node) ? contenuExistant(node) : [];
    if (parts.length === 1) {
      if (rescapes.length) { if (opts.onErreur) opts.onErreur(t('ihm_dossier_garde')); return; }
      arbre.splice(index, 1); return;
    }
    const parentPath = parts.slice(0, -1).join('.');
    const p = resoudre(parentPath);
    if (!p || !estConteneur(p)) return;
    p.child.splice(index, 1, ...rescapes);
    // Serie neuve du catalogue videe de son dernier episode : retiree aussi. Une
    // categorie ou un dossier crees a la main restent, pour les remplir ensuite.
    if (parts.length > 2 && p._new && !p._dossier && p.child.length === 0) supprimerParChemin(parentPath);
  }
  function contenuExistant(n) {
    const out = [];
    for (const c of n.child) {
      if (!c._new) out.push(c);
      else if (estConteneur(c)) out.push(...contenuExistant(c));
    }
    return out;
  }

  // Limite de saisie a 63 octets (creation + renommage de categorie).
  host.addEventListener('input', (e) => {
    const inp = e.target.closest('.bt-input'); if (!inp) return;
    const coupe = tronquerOctets(inp.value, MAX_OCTETS_TITRE);
    if (coupe !== inp.value) inp.value = coupe;
  });

  host.addEventListener('click', (e) => {
    // Saisie (renommage) et poignée de glisser : ne déclenchent pas le repli.
    if (e.target.closest('input, .bt-grip')) return;
    const b = e.target.closest('[data-act]'); if (!b) return;
    const act = b.getAttribute('data-act');
    // Actions de création (sans nœud cible).
    if (act === 'creer-ouvrir') { creating = true; render(); return; }
    if (act === 'creer-annuler') { creating = false; render(); return; }
    if (act === 'creer-ok') {
      const inp = host.querySelector('#btNouvelleCat');
      const v = tronquerOctets((inp ? inp.value : '').trim(), MAX_OCTETS_TITRE);
      creating = false;
      if (v) {
        const n = { uuid: uuidV4(), title: v, child: [], _new: true, _open: true, _dossier: true };
        arbre.push(n);
        render();
        // Illustration par defaut (asynchrone) : un conteneur _new sans _img
        // serait refuse a la publication.
        const g = gen;
        illustrerDefaut(n).then(() => { if (g !== gen) return; render(); if (opts.onChange) opts.onChange(); });
      } else {
        render();
      }
      if (opts.onChange) opts.onChange();
      return;
    }
    if (act === 'illustrer') { ouvrirEditeur(b.getAttribute('data-path')); return; }
    const node = resoudre(b.getAttribute('data-path')); if (!node) return;
    if (act === 'dossier') {
      if (filtre) return; // le nouveau dossier serait masque par la recherche
      const path = b.getAttribute('data-path');
      const n = { uuid: uuidV4(), title: t('ihm_dossier_defaut'), child: [], _new: true, _open: true, _dossier: true, _editing: true };
      node.child.push(n); node._open = true;
      const g = gen;
      // Pas de re-rendu tant que le nom est en cours de saisie (il serait efface).
      illustrerDefaut(n).then(() => { if (g !== gen) return; if (!n._editing) render(); if (opts.onChange) opts.onChange(); });
      render();
      const inp = host.querySelector('[data-input="' + path + '.' + (node.child.length - 1) + '"]');
      if (inp) { inp.focus(); inp.select(); }
      if (opts.onChange) opts.onChange();
      return;
    }
    if (act === 'toggle') { if (filtre) return; node._open = !node._open; }
    else if (act === 'rem') {
      // Nœud créé localement (non synchronisé) : suppression réelle immédiate.
      // Nœud de la boîte : on marque "à retirer" (effectif à la synchro).
      if (node._new) supprimerParChemin(b.getAttribute('data-path'));
      else node._rem = !node._rem;
      if (opts.onChange) opts.onChange();
    }
    else if (act === 'renommer') {
      node._editing = true; render();
      const inp = host.querySelector('[data-input="' + b.getAttribute('data-path') + '"]');
      if (inp) { inp.focus(); inp.select(); }
      return;
    } else if (act === 'renommer-ok') {
      const inp = host.querySelector('[data-input="' + b.getAttribute('data-path') + '"]');
      if (inp) { const v = tronquerOctets(inp.value.trim(), MAX_OCTETS_TITRE); if (v) node._titre = v; }
      node._editing = false;
      if (node._gen) regenererImage(node); // le nom cuit dans l'illustration suit le renommage
      if (opts.onChange) opts.onChange();
    } else if (act === 'renommer-annuler') { node._editing = false; }
    render();
  });

  // Entrée / Espace sur une ligne de conteneur (hors saisie) = déplier/replier.
  host.addEventListener('keydown', (e) => {
    if (!e.target.closest('input')) {
      const row = e.target.closest('.bt-row.bt-clic');
      if (row && (e.key === 'Enter' || e.key === ' ')) {
        e.preventDefault();
        const n = resoudre(row.getAttribute('data-path'));
        if (n && !filtre) { n._open = !n._open; render(); }
      }
      return;
    }
  });

  // Entrée = valider / Échap = annuler dans les champs (renommage, création).
  host.addEventListener('keydown', (e) => {
    const inp = e.target.closest('input'); if (!inp) return;
    if (e.key === 'Enter') { e.preventDefault(); const ok = inp.parentElement.querySelector('[data-act$="-ok"]'); if (ok) ok.click(); }
    else if (e.key === 'Escape') { const c = inp.parentElement.querySelector('[data-act$="-annuler"]'); if (c) c.click(); }
  });

  // ---- Glisser-deposer, comme dans "Mes histoires" : toute la ligne se saisit,
  // on lache DANS un dossier ou ENTRE deux lignes. Gere a la souris : le
  // glisser-deposer HTML5 est capricieux dans la webview. ----
  let glisse = null;        // { nodes, x, y, parti, fantome, cible, survol, minuterie }
  let vientDeGlisser = false;
  let ancre = null;         // debut d'une selection Maj-clic

  function cheminDe(node, liste = arbre, prefixe = '') {
    for (let i = 0; i < liste.length; i++) {
      const p = prefixe + i;
      if (liste[i] === node) return p;
      if (estConteneur(liste[i])) { const r = cheminDe(node, liste[i].child, p + '.'); if (r) return r; }
    }
    return '';
  }
  const parentDe = (node) => { const p = cheminDe(node).split('.'); return p.length > 1 ? resoudre(p.slice(0, -1).join('.')) : null; };
  const freres = (parent) => (parent ? parent.child : arbre);
  const hauteur = (n) => (estConteneur(n) ? 1 + Math.max(0, ...n.child.map(hauteur)) : 0);
  // peutAller : tous les noeuds peuvent-ils devenir enfants de `parent`
  // (null = racine) ? Les categories restent a la racine, rien d'autre n'y va ;
  // les stations radio ne quittent pas leur conteneur ; trois niveaux au plus.
  function peutAller(nodes, parent) {
    return nodes.every((n) => {
      const actuel = parentDe(n);
      if (actuel === parent) return true;            // simple changement d'ordre
      if (!actuel || !parent) return false;
      if (n.webradio || actuel.webradio) return false;
      const chemin = cheminDe(parent), src = cheminDe(n);
      if (chemin === src || chemin.startsWith(src + '.')) return false;
      const parts = chemin.split('.');
      for (let i = 1; i <= parts.length; i++) {
        const a = resoudre(parts.slice(0, i).join('.'));
        if (!a || a.webradio || a._rem) return false;
      }
      return parts.length + hauteur(n) <= NIVEAU_MAX_DOSSIER;
    });
  }
  // cibleSous : ou tomberait la selection au point (x, y) ?
  function cibleSous(x, y) {
    const el = document.elementFromPoint(x, y);
    const bloc = el && host.contains(el) && el.closest('.bt-node[data-dnd]');
    if (!bloc) return null;
    const node = resoudre(bloc.getAttribute('data-dnd'));
    if (!node || glisse.nodes.some((n) => n === node)) return null;
    const rangee = bloc.querySelector(':scope > .bt-row');
    const r = rangee.getBoundingClientRect();
    const f = Math.min(1, Math.max(0, (y - r.top) / r.height));
    const dossier = estConteneur(node) && !node.webradio && peutAller(glisse.nodes, node);
    const parent = parentDe(node);
    const range = peutAller(glisse.nodes, parent);
    if (dossier && (!range || (f > 0.25 && (f < 0.75 || node._open)))) return { node, mode: 'dans', bloc };
    if (!range) return null;
    return { node, mode: f < 0.5 ? 'avant' : 'apres', bloc };
  }
  function nettoyerReperes() {
    host.querySelectorAll('.dropinto,.bt-avant,.bt-apres').forEach((n) => n.classList.remove('dropinto', 'bt-avant', 'bt-apres'));
  }
  function appliquer(cible) {
    const nodes = glisse.nodes;
    const parent = cible.mode === 'dans' ? cible.node : parentDe(cible.node);
    const avant = nodes.map((n) => { const p = parentDe(n); return { n, p, i: freres(p).indexOf(n) }; });
    for (const n of nodes) { const l = freres(parentDe(n)); l.splice(l.indexOf(n), 1); }
    const liste = freres(parent);
    const i = cible.mode === 'dans' ? liste.length : liste.indexOf(cible.node) + (cible.mode === 'apres' ? 1 : 0);
    liste.splice(i, 0, ...nodes);
    if (parent) parent._open = true;
    // Rien a signaler ni a enregistrer si l'ordre n'a pas change.
    if (avant.every((a) => parentDe(a.n) === a.p && freres(a.p).indexOf(a.n) === a.i)) return;
    annulation = { avant, nb: nodes.length, nom: parent ? titre(parent) : '' };
    if (opts.onChange) opts.onChange();
  }
  function annuler() {
    const a = annulation; annulation = null;
    if (!a) return;
    for (const { n } of a.avant) { const l = freres(parentDe(n)); l.splice(l.indexOf(n), 1); }
    for (const { n, p, i } of [...a.avant].sort((x, y) => x.i - y.i)) freres(p).splice(i, 0, n);
    if (opts.onChange) opts.onChange();
    render();
  }
  function finGlisser(deposer) {
    const g = glisse; if (!g) return;
    clearTimeout(g.minuterie); clearInterval(g.defilement);
    window.removeEventListener('mousemove', surMouvement);
    window.removeEventListener('mouseup', surLacher);
    window.removeEventListener('keydown', surEchap, true);
    if (g.fantome) g.fantome.remove();
    nettoyerReperes();
    if (g.parti) {
      vientDeGlisser = true; setTimeout(() => { vientDeGlisser = false; }, 0);
      if (deposer && g.cible) appliquer(g.cible);
    }
    glisse = null;
    if (g.parti) render();
  }
  function viser() {
    if (!glisse || !glisse.parti) return;
    nettoyerReperes();
    const c = cibleSous(glisse.x, glisse.y);
    glisse.cible = c;
    if (c) c.bloc.classList.add(c.mode === 'dans' ? 'dropinto' : 'bt-' + c.mode);
    // Un dossier ferme s'ouvre si l'on s'attarde dessus.
    const survol = c && c.mode === 'dans' && !c.node._open ? c.node : null;
    if (survol !== glisse.survol) {
      clearTimeout(glisse.minuterie);
      glisse.survol = survol;
      if (survol) glisse.minuterie = setTimeout(() => { survol._open = true; render(); viser(); }, 700);
    }
  }
  function surMouvement(e) {
    if (!glisse) return;
    if (!glisse.parti) {
      if (Math.abs(e.clientX - glisse.x0) + Math.abs(e.clientY - glisse.y0) < 6) return;
      glisse.parti = true;
      glisse.fantome = document.createElement('div');
      glisse.fantome.className = 'glisse-fantome';
      glisse.fantome.textContent = glisse.nodes.length > 1
        ? t('ihm_boite_glisse_n', { n: glisse.nodes.length }) : titre(glisse.nodes[0]);
      (host.closest('.ihm-root') || document.body).appendChild(glisse.fantome);
      render();
      glisse.defilement = setInterval(() => {
        const bord = 70, y = glisse.y;
        const pas = y < bord ? -14 : y > window.innerHeight - bord ? 14 : 0;
        if (pas) { window.scrollBy(0, pas); viser(); }
      }, 30);
    }
    glisse.x = e.clientX; glisse.y = e.clientY;
    glisse.fantome.style.left = (e.clientX + 14) + 'px';
    glisse.fantome.style.top = (e.clientY + 10) + 'px';
    viser();
  }
  const surLacher = () => finGlisser(true);
  const surEchap = (e) => { if (e.key === 'Escape') { e.preventDefault(); finGlisser(false); } };
  host.addEventListener('mousedown', (e) => {
    if (filtre || e.button !== 0 || e.target.closest('input, button')) return;
    const bloc = e.target.closest('.bt-row') && e.target.closest('.bt-node[data-dnd]');
    const node = bloc && resoudre(bloc.getAttribute('data-dnd'));
    if (!node) return;
    e.preventDefault(); // ni selection de texte ni glisser natif de l'image
    let nodes = choisis.has(node) ? [...choisis].filter((n) => cheminDe(n)) : [node];
    // Ordre d'affichage, sans les noeuds deja emportes par leur dossier.
    const chemins = nodes.map(cheminDe);
    nodes = nodes.filter((n, i) => !chemins.some((c) => chemins[i].startsWith(c + '.')))
      .sort((a, b) => cheminDe(a).localeCompare(cheminDe(b), undefined, { numeric: true }));
    glisse = { nodes, x0: e.clientX, y0: e.clientY, x: e.clientX, y: e.clientY, parti: false, cible: null };
    window.addEventListener('mousemove', surMouvement);
    window.addEventListener('mouseup', surLacher);
    window.addEventListener('keydown', surEchap, true);
  });
  // Selection : clic sur une histoire, ⌘/Ctrl-clic pour en ajouter, Maj-clic
  // pour une plage. En capture, avant le repli des dossiers.
  host.addEventListener('click', (e) => {
    if (vientDeGlisser) { e.stopImmediatePropagation(); e.preventDefault(); return; }
    if (e.target.closest('[data-annuler-depl]')) { e.stopImmediatePropagation(); annuler(); return; }
    if (e.target.closest('input, button')) { annulation = null; return; }
    const bloc = e.target.closest('.bt-row') && e.target.closest('.bt-node[data-dnd]');
    const node = bloc && resoudre(bloc.getAttribute('data-dnd'));
    if (!node) return;
    if (e.metaKey || e.ctrlKey) {
      if (choisis.has(node)) choisis.delete(node); else choisis.add(node);
      ancre = node;
    } else if (e.shiftKey && ancre) {
      const visibles = [...host.querySelectorAll('.bt-node[data-dnd]')].map((el) => resoudre(el.getAttribute('data-dnd')));
      const i = visibles.indexOf(ancre), j = visibles.indexOf(node);
      if (i >= 0 && j >= 0) visibles.slice(Math.min(i, j), Math.max(i, j) + 1).forEach((n) => choisis.add(n));
    } else {
      choisis.clear(); ancre = node;
      if (estConteneur(node)) { render(); return; } // laisse le clic deplier
      choisis.add(node);
    }
    e.stopImmediatePropagation();
    render();
  }, true);
  // Dépôt d'un fichier image sur une illustration de catégorie.
  host.addEventListener('dragover', (e) => {
    if (e.dataTransfer && Array.from(e.dataTransfer.types || []).indexOf('Files') > -1) {
      const ill = e.target.closest('.bt-ill.editable');
      host.querySelectorAll('.bt-ill.dropimg').forEach((n) => { if (n !== ill) n.classList.remove('dropimg'); });
      if (ill) { e.preventDefault(); ill.classList.add('dropimg'); }
    }
  });
  host.addEventListener('drop', (e) => {
    const ill = e.target.closest('.bt-ill.editable[data-path]');
    if (ill && e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files.length) {
      e.preventDefault();
      const f = Array.from(e.dataTransfer.files).find((x) => x.type && x.type.startsWith('image/'));
      ill.classList.remove('dropimg');
      if (f) appliquerImage(ill.getAttribute('data-path'), f);
    }
  });
  host.addEventListener('dragstart', (e) => e.preventDefault());

  return {
    setUnNiveau(v) { unNiveau = !!v; },
    charger(nodes, mac) { gen++; finGlisser(false); choisis.clear(); annulation = null; arbre = Array.isArray(nodes) ? nodes : []; macBoite = mac || ''; imagesEchec.clear(); render(); },
    // setTailles : injecte la carte uuid -> octets (inventaire boite + ajouts) et re-rend.
    setTailles(map) { tailles = map || {}; render(); },
    filtrer(texte) { filtre = normaliser(texte); render(); },
    // Panneau Radio : etat et action (le bouton vit hors de l'arbre).
    aDesRadios() { return aDesRadios(); },
    ajouterRadios(btn) { return ajouterRadios(btn); },
    // majFavoris : injecte l'ensemble des uuids favoris (fav.bin) et re-rend les etoiles.
    majFavoris(set) { favSet = set instanceof Set ? set : new Set(set || []); render(); },
    // arbreActuel : arbre de travail courant (avec drapeaux d'edition), pour persistance.
    arbreActuel() { return arbre; },
    vide() { gen++; finGlisser(false); choisis.clear(); annulation = null; arbre = []; render(); },
    // compteurs : histoires sur la boite (a retirer comprises), a ajouter, a
    // retirer (cascade prise en compte).
    compteurs() {
      let on = 0, rem = 0, add = 0;
      const walk = (n, anc) => {
        const r = anc || !!n._rem;
        if (!estConteneur(n)) {
          // "Sur l'enceinte" = ce qui y est AUJOURD'HUI : une histoire marquee
          // a retirer y reste jusqu'a la synchro ; un ajout n'y est pas encore.
          const nw = !!n._new;
          if (!nw) on++;
          if (r) rem++; else if (nw) add++;
          return;
        }
        for (const c of n.child) walk(c, r);
      };
      arbre.forEach((c) => walk(c, false));
      return { surBoite: on, aRetirer: rem, aAjouter: add };
    },
  };
}
