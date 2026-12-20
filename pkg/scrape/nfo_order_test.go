package scrape

import (
	"path/filepath"
	"testing"
)

func TestNFOPrefersMovieNFOAndDiscRoot(t *testing.T) {
	it := &Item{Kind: KindMovie, Paths: []string{filepath.Join("Z:", "movie", "Film.2016", "Film.mkv")}}
	cands := nfoCandidates(it)
	if len(cands) < 2 || filepath.Base(cands[0]) != "movie.nfo" {
		t.Fatalf("candidates = %v", cands)
	}
	disc := &Item{Kind: KindMovie, Paths: []string{filepath.Join("Z:", "movie", "[BDMV] Demon Slayer", "BD_VIDEO", "BDMV", "STREAM", "00001.m2ts")}}
	dc := nfoCandidates(disc)
	if len(dc) == 0 || filepath.Base(filepath.Dir(dc[0])) != "[BDMV] Demon Slayer" || filepath.Base(dc[0]) != "movie.nfo" {
		t.Fatalf("disc candidates = %v", dc)
	}
}
