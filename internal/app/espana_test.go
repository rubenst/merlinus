package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSeriesRTVE(t *testing.T) {
	if n := len(seriesRTVE("")); n != len(programmesRTVE) {
		t.Fatalf("liste complete : %d", n)
	}
	s := seriesRTVE("Musica")
	if len(s) != 1 || s[0].ID != "rtve-119930" || s[0].UUID == "" {
		t.Fatalf("recherche sans accent : %+v", s)
	}
}

func TestFeedEspanaRTVE(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<rss><channel><item><title>Uno</title><guid>g1</guid>` +
			`<enclosure url="https://example.test/a.mp3" type="audio/mpeg"/></item></channel></rss>`))
	}))
	defer srv.Close()
	ancien := fluxRTVE
	fluxRTVE = func(string) string { return srv.URL }
	defer func() { fluxRTVE = ancien }()

	a := NewApp()
	f, err := a.feedEspana("rtve-1")
	if err != nil || len(f.Episodes) != 1 || f.Episodes[0].AudioSrc != "https://example.test/a.mp3" {
		t.Fatalf("flux : %v %+v", err, f)
	}
}
