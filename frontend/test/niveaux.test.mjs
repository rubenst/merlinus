// node frontend/test/niveaux.test.mjs
import assert from 'node:assert';
import { aplatir, retablir, categorieDe } from '../src/niveaux.js';
const h = (u, x) => ({ uuid: u, title: u, ...x });
const d = (u, child, x) => ({ uuid: u, title: u, child, ...x });
const depart = () => [d('cat', [h('a'), d('serie', [h('b'), h('c'), d('sous', [h('e')])]), d('jetee', [h('f')], { _rem: true })]), d('radio', [d('station', [])], { webradio: 1 })];
const arbre = depart(), mem = [];
assert(await aplatir(arbre, mem, async () => 'IMG'));
assert.deepStrictEqual(arbre[0].child.map((n) => n.uuid), ['a', 'b', 'c', 'e', 'f']);
assert(arbre[0].child[4]._rem, 'retrait conserve');
assert.strictEqual(arbre[1].child.length, 1, 'radios intactes');
assert.strictEqual(categorieDe(mem, 'sous'), 'cat');
assert(!(await aplatir(arbre, mem, async () => '')), 'deja plat');
assert(retablir(arbre, mem));
const serie = arbre[0].child.find((n) => n.uuid === 'serie');
assert.deepStrictEqual(serie.child.map((n) => n.uuid), ['b', 'c', 'sous']);
assert.deepStrictEqual(serie.child[2].child.map((n) => n.uuid), ['e']);
assert(serie._new && serie._img === 'IMG');
// Dossier encore sur la boite : pas marque neuf.
const a2 = depart(), m2 = [];
await aplatir(a2, m2, async () => '');
retablir(a2, m2, new Set(['serie']));
const s2 = a2[0].child.find((n) => n.uuid === 'serie');
assert(!s2._new, 'serie presente sur la boite');
assert(s2.child.find((n) => n.uuid === 'sous')._new, 'sous-dossier absent : neuf');
console.log('niveaux OK');
