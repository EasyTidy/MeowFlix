package scrape

import "strings"

// genreDef is one canonical TMDB genre in English and Chinese. Aliases are
// matched case-insensitively (English) or exactly (Chinese) so NFO files,
// TMDB responses in different languages and older rows all collapse onto one
// shelf/filter name.
type genreDef struct {
	en      string
	zh      string
	aliases []string
}

var genreDefs = []genreDef{
	{en: "Action", zh: "动作", aliases: []string{"action", "动作", "动作片"}},
	{en: "Adventure", zh: "冒险", aliases: []string{"adventure", "冒险"}},
	{en: "Animation", zh: "动画", aliases: []string{"animation", "动画", "动漫"}},
	{en: "Comedy", zh: "喜剧", aliases: []string{"comedy", "喜剧"}},
	{en: "Crime", zh: "犯罪", aliases: []string{"crime", "犯罪"}},
	{en: "Documentary", zh: "纪录", aliases: []string{"documentary", "纪录", "纪录片"}},
	{en: "Drama", zh: "剧情", aliases: []string{"drama", "剧情"}},
	{en: "Family", zh: "家庭", aliases: []string{"family", "家庭"}},
	{en: "Fantasy", zh: "奇幻", aliases: []string{"fantasy", "奇幻"}},
	{en: "History", zh: "历史", aliases: []string{"history", "历史"}},
	{en: "Horror", zh: "恐怖", aliases: []string{"horror", "恐怖"}},
	{en: "Music", zh: "音乐", aliases: []string{"music", "音乐"}},
	{en: "Mystery", zh: "悬疑", aliases: []string{"mystery", "悬疑"}},
	{en: "Romance", zh: "爱情", aliases: []string{"romance", "爱情"}},
	{en: "Science Fiction", zh: "科幻", aliases: []string{"science fiction", "sci-fi", "sci fi", "scifi", "科幻", "科幻片"}},
	{en: "TV Movie", zh: "电视电影", aliases: []string{"tv movie", "电视电影"}},
	{en: "Thriller", zh: "惊悚", aliases: []string{"thriller", "suspense", "惊悚", "悬疑惊悚"}},
	{en: "War", zh: "战争", aliases: []string{"war", "战争"}},
	{en: "Western", zh: "西部", aliases: []string{"western", "西部"}},
	{en: "Action & Adventure", zh: "动作冒险", aliases: []string{"action & adventure", "动作冒险"}},
	{en: "Kids", zh: "儿童", aliases: []string{"kids", "儿童"}},
	{en: "News", zh: "新闻", aliases: []string{"news", "新闻"}},
	{en: "Reality", zh: "真人秀", aliases: []string{"reality", "真人秀"}},
	{en: "Sci-Fi & Fantasy", zh: "科幻奇幻", aliases: []string{"sci-fi & fantasy", "科幻奇幻"}},
	{en: "Soap", zh: "肥皂剧", aliases: []string{"soap", "肥皂剧"}},
	{en: "Talk", zh: "脱口秀", aliases: []string{"talk", "脱口秀"}},
	{en: "War & Politics", zh: "战争政治", aliases: []string{"war & politics", "战争政治"}},
}

var genreByAlias = func() map[string]genreDef {
	out := map[string]genreDef{}
	for _, d := range genreDefs {
		out[strings.ToLower(d.en)] = d
		for _, a := range d.aliases {
			out[strings.ToLower(strings.TrimSpace(a))] = d
		}
	}
	return out
}()

// NormalizeGenreName maps a known TMDB genre alias to the canonical name in
// the requested metadata language. Chinese languages get the Chinese name;
// other non-empty languages get the English name; an empty language leaves
// the trimmed name unchanged. Unknown genres are trimmed and preserved.
func NormalizeGenreName(name, lang string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	l := strings.ToLower(strings.TrimSpace(lang))
	target := "en"
	switch {
	case l == "":
		target = ""
	case strings.HasPrefix(l, "zh"):
		target = "zh"
	}
	if target == "" {
		return name
	}
	d, ok := genreByAlias[strings.ToLower(name)]
	if !ok {
		return name
	}
	if target == "zh" {
		return d.zh
	}
	return d.en
}

// NormalizeGenreNames normalizes every genre and removes duplicates that
// collapsed onto the same canonical name (e.g. "Action" and "动作").
func NormalizeGenreNames(names []string, lang string) []string {
	out := make([]string, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, n := range names {
		norm := NormalizeGenreName(n, lang)
		if norm == "" {
			continue
		}
		key := strings.ToLower(norm)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, norm)
	}
	return out
}
