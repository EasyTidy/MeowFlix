package daemon

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/EasyTidy/MeowFlix/internal/ui"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

var subtitleExts = map[string]bool{
	".srt": true, ".ass": true, ".ssa": true, ".vtt": true, ".sub": true,
}

var subtitleLangTags = map[string]string{
	"zh": "zh", "zh-hans": "zh-Hans", "zh-hant": "zh-Hant", "chs": "zh-Hans",
	"cht": "zh-Hant", "chi": "zh", "zho": "zh", "zh_cn": "zh-Hans", "zh_tw": "zh-Hant",
	"en": "en", "eng": "en", "ja": "ja", "jpn": "ja", "ko": "ko", "kor": "ko",
	"fr": "fr", "fre": "fr", "fra": "fr", "de": "de", "ger": "de", "deu": "de",
	"es": "es", "spa": "es", "ru": "ru", "rus": "ru",
}

// scanSubtitleFiles finds sidecar subtitles next to videoPath that share its
// basename (Movie.srt, Movie.zh.ass, Movie.forced.zh.srt, ...).
func scanSubtitleFiles(videoPath string) []ui.ExternalSubtitle {
	dir := filepath.Dir(videoPath)
	base := filepath.Base(videoPath)
	videoBase := strings.TrimSuffix(base, filepath.Ext(base))
	lowerBase := strings.ToLower(videoBase)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []ui.ExternalSubtitle
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if !subtitleExts[ext] {
			continue
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		lowerStem := strings.ToLower(stem)
		var tagPart string
		switch {
		case lowerStem == lowerBase:
			tagPart = ""
		case strings.HasPrefix(lowerStem, lowerBase+"."):
			tagPart = stem[len(videoBase)+1:]
		default:
			continue
		}
		sub := ui.ExternalSubtitle{Path: filepath.Join(dir, name)}
		if strings.TrimSpace(tagPart) != "" {
			tags := strings.Split(tagPart, ".")
			sub.Title = tagPart
			for _, tag := range tags {
				lower := strings.ToLower(tag)
				if lower == "forced" {
					sub.Forced = true
					continue
				}
				if lang, ok := subtitleLangTags[lower]; ok && sub.Language == "" {
					sub.Language = lang
				}
			}
		}
		out = append(out, sub)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func (d *Daemon) subtitleCacheRoot() string {
	if d.opts.ConfigPath != "" {
		return filepath.Join(filepath.Dir(d.opts.ConfigPath), "cache", "subtitles")
	}
	return filepath.Join(os.TempDir(), "meowflix-subtitles")
}

type cacheKey struct{ path, mod, size string }

func (d *Daemon) externalSubtitlesFor(videoPath string) []ui.ExternalSubtitle {
	if strings.HasPrefix(videoPath, "http://") || strings.HasPrefix(videoPath, "https://") {
		return nil
	}
	subs := scanSubtitleFiles(videoPath)
	for i := range subs {
		cache, err := d.materializeSubtitle(subs[i].Path)
		if err != nil {
			if d.log != nil {
				d.log.Debug("subtitle skipped", "path", subs[i].Path, "err", err.Error())
			}
			continue
		}
		subs[i].CachePath = cache
	}
	out := subs[:0]
	for _, s := range subs {
		if s.CachePath != "" {
			out = append(out, s)
		}
	}
	return out
}

const subtitleMaxBytes = 10 << 20

// materializeSubtitle converts a subtitle file to UTF-8 in the cache dir and
// returns the cached path. The cache name includes mtime and size so an edited
// source file invalidates it.
func (d *Daemon) materializeSubtitle(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Size() > subtitleMaxBytes {
		return "", fmt.Errorf("subtitle too large: %d bytes", info.Size())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text, err := decodeSubtitleText(raw)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	dirHash := sha256.Sum256([]byte(abs))
	cacheDir := filepath.Join(d.subtitleCacheRoot(), hex.EncodeToString(dirHash[:8]))
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return "", err
	}
	verHash := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", abs, info.ModTime().UnixNano(), info.Size())))
	ext := strings.ToLower(filepath.Ext(path))
	name := hex.EncodeToString(verHash[:8]) + ".utf8" + ext
	out := filepath.Join(cacheDir, name)
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if err := os.WriteFile(out, text, 0o600); err != nil {
		return "", err
	}
	return out, nil
}

// decodeSubtitleText converts common subtitle encodings to UTF-8.
func decodeSubtitleText(raw []byte) ([]byte, error) {
	if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		return raw[3:], nil
	}
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		return transformBytes(unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder(), raw)
	}
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		return transformBytes(unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewDecoder(), raw)
	}
	// BOM-less UTF-16: ASCII/Latin text leaves NUL bytes in one byte lane.
	if len(raw) >= 4 {
		evenZeros, oddZeros := 0, 0
		for i, b := range raw {
			if b != 0 {
				continue
			}
			if i%2 == 0 {
				evenZeros++
			} else {
				oddZeros++
			}
		}
		half := len(raw) / 2
		if oddZeros > half/4 && evenZeros < oddZeros/4 {
			return transformBytes(unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewDecoder(), raw)
		}
		if evenZeros > half/4 && oddZeros < evenZeros/4 {
			return transformBytes(unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM).NewDecoder(), raw)
		}
	}
	if utf8.Valid(raw) {
		return raw, nil
	}
	gb, gbErr := transformBytes(simplifiedchinese.GB18030.NewDecoder(), raw)
	big5, bigErr := transformBytes(traditionalchinese.Big5.NewDecoder(), raw)
	switch {
	case gbErr == nil && bigErr == nil:
		if chineseScore(big5) > chineseScore(gb) {
			return big5, nil
		}
		return gb, nil
	case gbErr == nil:
		return gb, nil
	case bigErr == nil:
		return big5, nil
	default:
		return nil, fmt.Errorf("unsupported subtitle encoding")
	}
}

func transformBytes(t transform.Transformer, raw []byte) ([]byte, error) {
	out, _, err := transform.Bytes(t, raw)
	if err != nil {
		return nil, err
	}
	return out, nil
}

const commonChinese = "的一是不了在人有我他这中大来上国个到说们为子和你地出道也时年得就那要下以生会自着去之过家学对可她里后小么心多天而能好都然没日于起还发成事只作当想看文无开手十用主行方又如前所本见经头面公同三已老从动两长知民样现分将外但身些与高意进把法此实回二理美点月明其种声全工己话儿者向情部正名定女问力机给等几很业最间新什打便位因重被走电四第门相次东政海口使教西再平真听世气信北少关并内加化由却代军产入先山五太水万市眼体别处总才场师书比住员九笑性通目华报立马命张活难神数件安表原车白应路期叫死常提感金何更反合放做系计或司利受光王果亲界及今京务制解各任至清物台象记边共风战干接它许八特觉望直服毛林题建南度统色字请交爱让认算论百吃义科怎元社术结六功指思非流每青管夫连远资队跟带花快条院变联言权往展该领传近留红治决周保达办运武半候七必城父强步完革深区即求品士转量空甚众技轻程告江语英基派满式李息写呢识极令黄德收脸钱党倒未持取设始版双历越史商千片容研像找友孩站广改议形委早房音火际则首单据导影失拿网香似斯专石若兵弟谁校读志飞观争究包组造落视济喜离虽坏兴切团复养急增支"

func chineseScore(b []byte) int {
	score := 0
	for _, r := range string(b) {
		if strings.ContainsRune(commonChinese, r) {
			score++
		}
	}
	return score
}
