package soundcarrot

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func serveur(t *testing.T) *Client {
	t.Helper()
	pages := map[string]string{
		"/sitemap-shows.xml": `<urlset><url><loc>https://soundcarrot.com/es/explorar/uno/</loc></url>` +
			`<url><loc>https://soundcarrot.com/fr/explorer/deux/</loc></url>` +
			`<url><loc>https://soundcarrot.com/de/explorar/zwei/</loc></url></urlset>`,
		"/fr/explorer/deux/": `<script type="application/ld+json">{"@type":"PodcastSeries","name":"Deux","webFeed":"https://x.test/2"}</script>`,
		"/es/explorar/uno/": `<head><script type="application/ld+json">{"@type":"PodcastSeries","name":"Uno",` +
			`"description":"Dinosaurios<hr>","image":"https://x.test/i.webp","webFeed":"https://x.test/rss","author":{"name":"Ana"}}</script><button data-podcast-ages="[&quot;Under-5s&quot;]">`,
		"/sitemap.xml":                        `<sitemapindex><sitemap><loc>https://soundcarrot.com/sitemap-episodes/1.xml</loc></sitemap></sitemapindex>`,
		"/sitemap-episodes/1.xml":             `<urlset><url><loc>https://soundcarrot.com/es/explorar/uno/el-d-a-del-volc-n/</loc></url></urlset>`,
		"/es/explorar/uno/el-d-a-del-volc-n/": `<script type="application/ld+json">{"@type":"PodcastEpisode","name":"El día del volcán"}</script>`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(p))
	}))
	t.Cleanup(srv.Close)
	return &Client{HTTP: srv.Client(), Base: srv.URL}
}

func TestIndexEtRecherche(t *testing.T) {
	c := serveur(t)
	shows, complet, err := c.Index(nil)
	if err != nil || !complet || len(shows) != 2 || shows[1].Cle != "fr/deux" || shows[0].Cle != "es/uno" || shows[0].Desc != "Dinosaurios" || len(shows[0].Ages) != 1 {
		t.Fatalf("index : %v %v %+v", err, complet, shows)
	}
	if got := Chercher(shows, Mots("los dinosaurios")); len(got) != 1 {
		t.Fatalf("recherche : %+v", got)
	}
	repris, _, err := c.Index([]Show{{Cle: "es/uno", Titre: "Deja lu"}})
	if err != nil || repris[0].Titre != "Deja lu" || len(repris) != 2 {
		t.Fatalf("reprise : %v %+v", err, repris)
	}
	eps, err := c.Episodes()
	if err != nil || len(eps) != 1 {
		t.Fatalf("episodes : %v %+v", err, eps)
	}
	trouves := ChercherEpisodes(eps, Mots("volcán"), nil)
	if len(trouves) != 1 {
		t.Fatalf("recherche d'episode : %+v", trouves)
	}
	if titres := c.TitresEpisodes(trouves); titres[0] != "El día del volcán" {
		t.Fatalf("titre : %v", titres)
	}
	if CleValide("es/../json") {
		t.Fatal("cle acceptee a tort")
	}
}
