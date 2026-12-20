package scrape

import (
	"encoding/binary"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
)

// NFOInfo is the subset of an Emby/Jellyfin/Kodi NFO file the index reuses.
type NFOInfo struct {
	Title    string
	Year     int
	Overview string
	Rating   float64
	Runtime  int
	Genres   []string
	TMDBID   int64
}

type nfoXML struct {
	Title     string   `xml:"title"`
	Year      int      `xml:"year"`
	Premiered string   `xml:"premiered"`
	Plot      string   `xml:"plot"`
	Outline   string   `xml:"outline"`
	Rating    float64  `xml:"rating"`
	Runtime   int      `xml:"runtime"`
	Genres    []string `xml:"genre"`
	TMDBID    int64    `xml:"tmdbid"`
	UniqueIDs []struct {
		Type  string `xml:"type,attr"`
		Value string `xml:",chardata"`
	} `xml:"uniqueid"`
}

// nfoCandidates lists the NFO files an item may have, best match first.
func nfoCandidates(it *Item) []string {
	if len(it.Paths) == 0 {
		return nil
	}
	switch it.Kind {
	case KindMovie:
		p := it.Paths[0]
		dir := filepath.Dir(p)
		base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		var out []string
		// Blu-ray/DVD folders: the disc root's movie.nfo is authoritative;
		// per-stream NFOs under BDMV/STREAM are usually junk and must not
		// rename the movie to "00001".
		if discDir, ok := discMovieDir(p); ok {
			out = append(out,
				filepath.Join(discDir, "movie.nfo"),
				filepath.Join(discDir, "BD_VIDEO", "movie.nfo"),
			)
		}
		// Folder-level movie.nfo wins over a video-named sidecar: release
		// folders often ship a stale/wrong sidecar with the video name while
		// movie.nfo was curated for the actual film.
		movieNFO := filepath.Join(dir, "movie.nfo")
		out = append(out, movieNFO)
		videoNFO := filepath.Join(dir, base+".nfo")
		if videoNFO != movieNFO {
			out = append(out, videoNFO)
		}
		return out
	case KindSeries:
		return []string{filepath.Join(it.Paths[0], "tvshow.nfo")}
	case KindEpisode:
		p := it.Paths[0]
		dir := filepath.Dir(p)
		base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		return []string{filepath.Join(dir, base+".nfo")}
	}
	return nil
}

// ReadNFO parses an NFO file. It accepts UTF-8 (with or without BOM) and
// UTF-16 files and ignores malformed documents.
func ReadNFO(path string) (*NFOInfo, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 2<<20))
	if err != nil || len(data) == 0 {
		return nil, false
	}
	data = decodeNFOBytes(data)
	var doc nfoXML
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, false
	}
	info := &NFOInfo{
		Title:    strings.TrimSpace(doc.Title),
		Year:     doc.Year,
		Overview: strings.TrimSpace(orDefault(doc.Plot, doc.Outline)),
		Rating:   doc.Rating,
		Runtime:  doc.Runtime,
		TMDBID:   doc.TMDBID,
	}
	if info.Year == 0 && len(doc.Premiered) >= 4 {
		if y, err := strconv.Atoi(doc.Premiered[:4]); err == nil {
			info.Year = y
		}
	}
	for _, g := range doc.Genres {
		if g = strings.TrimSpace(g); g != "" {
			info.Genres = append(info.Genres, g)
		}
	}
	if info.TMDBID == 0 {
		for _, uid := range doc.UniqueIDs {
			if strings.Contains(strings.ToLower(uid.Type), "tmdb") {
				if id, err := strconv.ParseInt(strings.TrimSpace(uid.Value), 10, 64); err == nil {
					info.TMDBID = id
					break
				}
			}
		}
	}
	if info.Title == "" && info.Overview == "" && info.Year == 0 && info.TMDBID == 0 && len(info.Genres) == 0 {
		return nil, false
	}
	return info, true
}

func decodeNFOBytes(data []byte) []byte {
	// UTF-8 BOM
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return data[3:]
	}
	// UTF-16 LE/BE BOM
	if len(data) >= 2 && (data[0] == 0xFF && data[1] == 0xFE || data[0] == 0xFE && data[1] == 0xFF) {
		little := data[0] == 0xFF
		body := data[2:]
		u16 := make([]uint16, 0, len(body)/2)
		for i := 0; i+1 < len(body); i += 2 {
			if little {
				u16 = append(u16, binary.LittleEndian.Uint16(body[i:i+2]))
			} else {
				u16 = append(u16, binary.BigEndian.Uint16(body[i:i+2]))
			}
		}
		return []byte(string(utf16.Decode(u16)))
	}
	return data
}

// applyNFO checks for a local NFO next to the item and fills the item from it.
// It reports whether an NFO was found and applied.
func applyNFO(it *Item) bool {
	for _, cand := range nfoCandidates(it) {
		info, ok := ReadNFO(cand)
		if !ok {
			continue
		}
		if info.Title != "" {
			it.Title = info.Title
		}
		if info.Year > 0 {
			it.Year = info.Year
		}
		if info.Overview != "" {
			it.Overview = info.Overview
		}
		if info.Rating > 0 {
			it.Rating = info.Rating
		}
		if info.Runtime > 0 {
			it.Runtime = info.Runtime
		}
		if len(info.Genres) > 0 {
			it.Genres = info.Genres
		}
		if info.TMDBID > 0 {
			it.TMDBID = info.TMDBID
		}
		it.State = MatchNFO
		it.Score = 1
		return true
	}
	return false
}
