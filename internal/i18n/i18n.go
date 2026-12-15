// Package i18n translates the user-facing messages MeowFlix produces itself
// (status, tray menu, settings-page results).
//
// Keys are stable English identifiers (see keys.go), one table per language
// (zh.go is the source, en.go the fallback). A missing translation degrades to
// English and only then to the identifier, never to an empty string. Messages
// that wrap Go errors keep the error text as-is.
//
// Adding a language: create `ja.go` exporting `jaMessages`, then register it in
// [catalog]. Values must keep the fmt verbs in the same order. Untranslated
// keys fall back to English, so a partial table can be merged;
// `TestEveryMessageTranslated` requires English itself to stay complete.
package i18n

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
)

const (
	ZH = "zh"
	EN = "en"
)

// catalog holds one table per language. Chinese is the source and English the
// fallback, so both must be complete.
var catalog = map[string]map[Key]string{
	ZH: zhMessages,
	EN: enMessages,
}

// Languages are the languages the daemon itself speaks, "auto" first. The
// settings page may offer more: ui.language accepts any well-formed tag, and an
// unregistered one falls back to English.
var Languages = append([]string{"auto"}, sortedLanguages()...)

func sortedLanguages() []string {
	langs := make([]string, 0, len(catalog))
	for lang := range catalog {
		langs = append(langs, lang)
	}
	sort.Strings(langs)
	return langs
}

var current atomic.Value // string; process default (tray, message boxes)

// Normalize resolves a ui.language value or locale ("zh-CN", "en-US") to a
// registered tag. "auto" follows the system; unknown tags fall back to English,
// so a typo in the config cannot silently switch the daemon to Chinese.
func Normalize(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if l == "" || l == "auto" {
		return System()
	}
	if _, ok := catalog[l]; ok {
		return l
	}
	if i := strings.IndexAny(l, "-_"); i > 0 {
		if base := l[:i]; catalogHas(base) {
			return base
		}
	}
	return EN
}

func catalogHas(lang string) bool {
	_, ok := catalog[lang]
	return ok
}

// SetDefault sets the process language from ui.language.
func SetDefault(lang string) { current.Store(Normalize(lang)) }

// Default is the process language (system language until SetDefault).
func Default() string {
	if v, ok := current.Load().(string); ok && v != "" {
		return v
	}
	return System()
}

// T translates key into lang and formats it with args (fmt verbs).
func T(lang string, key Key, args ...any) string {
	s := translate(Normalize(lang), key)
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// translate looks up key in lang, then English, then surfaces the identifier so
// a missing entry is visible in debug builds instead of rendering as empty.
func translate(lang string, key Key) string {
	if table, ok := catalog[lang]; ok {
		if v, ok := table[key]; ok {
			return v
		}
	}
	if lang != EN {
		if v, ok := catalog[EN][key]; ok {
			return v
		}
	}
	return string(key)
}

// Msg is a message translated when it is shown, so a status set while the
// page was Chinese reads in English after switching.
type Msg struct {
	Format Key
	Args   []any
}

// M builds a Msg.
func M(key Key, args ...any) Msg { return Msg{Format: key, Args: args} }

// In renders m in lang ("" for an empty Msg). Msg arguments and errors made
// with Errorf are rendered in lang too.
func (m Msg) In(lang string) string {
	if m.Format == "" {
		return ""
	}
	args := make([]any, len(m.Args))
	for i, a := range m.Args {
		switch v := a.(type) {
		case Msg:
			args[i] = v.In(lang) // nested message
		case error:
			args[i] = ErrorIn(v, lang)
		default:
			args[i] = a
		}
	}
	return T(lang, m.Format, args...)
}

// Empty reports whether m has no text.
func (m Msg) Empty() bool { return m.Format == "" }

// Error is an error whose text is translated by the caller's language.
type Error struct{ Msg }

// Errorf builds a translatable error.
func Errorf(key Key, args ...any) error { return &Error{M(key, args...)} }

func (e *Error) Error() string { return e.In(Default()) }

// ErrorIn renders err in lang when it is translatable, else its plain text.
func ErrorIn(err error, lang string) string {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) && e.Error() == err.Error() {
		return e.In(lang) // err is (or only wraps) a translatable error
	}
	return err.Error()
}
