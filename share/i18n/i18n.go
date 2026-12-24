// Package i18n translates the texts the server sends to people (emails) into the languages Procy speaks.
//
// The English text is its own key: Sprintf(lang, "Hello %s", name) looks the format up in the catalog of lang
// (locales/<code>.json, embedded) and formats the translation, or the English format when there is none. So English
// output is exactly what fmt.Sprintf gives, and a missing translation shows English. A translation may reorder the
// arguments with indexed verbs (%[2]s); it uses the same verbs as the English text (a %q may be a %s in the
// language's own quotes). One key is one sentence or paragraph: never join translated pieces into a sentence.
//
// Only texts for people go through here. Logs, audit entries, stored states, API errors and anything compared stay
// English.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Lang is a language Procy speaks, as a BCP 47 tag ("de", "pt-BR"); "" is none (English where a text is needed).
type Lang string

// The languages.
const (
	English    Lang = "en"
	German     Lang = "de"
	French     Lang = "fr"
	Spanish    Lang = "es"
	Portuguese Lang = "pt-BR"
	Japanese   Lang = "ja"
	Italian    Lang = "it"
)

// Languages are the languages Procy speaks, English first.
var Languages = []Lang{English, German, French, Spanish, Portuguese, Japanese, Italian}

// String returns the tag; "" for none.
func (l Lang) String() string { return string(l) }

// OrEnglish is l, or English for none.
func (l Lang) OrEnglish() Lang {
	if l == "" {
		return English
	}
	return l
}

// Parse returns the language of a tag ("de", "de-AT", "PT_br", "pt" is Brazilian Portuguese), "" when it isn't
// one of Languages (or is "auto").
func Parse(tag string) Lang {
	tag = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(tag, "_", "-")))
	primary, _, _ := strings.Cut(tag, "-")
	switch primary {
	case "en":
		return English
	case "de":
		return German
	case "fr":
		return French
	case "es":
		return Spanish
	case "pt":
		return Portuguese
	case "ja":
		return Japanese
	case "it":
		return Italian
	}
	return ""
}

// FromAcceptLanguage returns the first of the languages of an Accept-Language header, by their q values, that is
// ours (English too); "" when none is.
func FromAcceptLanguage(header string) Lang {
	type choice struct {
		lang Lang
		q    float64
		pos  int
	}
	var choices []choice
	for i, part := range strings.Split(header, ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		for _, p := range strings.Split(params, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
				if err != nil {
					f = 0
				}
				q = f
			}
		}
		if l := Parse(tag); l != "" && q > 0 {
			choices = append(choices, choice{lang: l, q: q, pos: i})
		}
	}
	if len(choices) == 0 {
		return ""
	}
	sort.SliceStable(choices, func(a, b int) bool { return choices[a].q > choices[b].q })
	return choices[0].lang
}

//go:embed locales/*.json
var files embed.FS

// entry is a translation: a text, or the plural forms of a count (N).
type entry struct {
	text  string
	forms map[string]string // "one", "other"
}

func (e *entry) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, &e.text); err == nil {
		return nil
	}
	return json.Unmarshal(b, &e.forms)
}

var (
	loadOnce sync.Once
	catalogs map[Lang]map[string]entry
	loadErr  error
)

func load() {
	catalogs = map[Lang]map[string]entry{}
	for _, l := range Languages[1:] {
		b, err := files.ReadFile(path.Join("locales", string(l)+".json"))
		if err != nil {
			continue // a language without a catalog is English
		}
		c := map[string]entry{}
		if err := json.Unmarshal(b, &c); err != nil {
			loadErr = fmt.Errorf("i18n: locales/%s.json: %w", l, err)
			continue
		}
		catalogs[l] = c
	}
}

func lookup(l Lang, key string) (entry, bool) {
	if l == "" || l == English {
		return entry{}, false
	}
	loadOnce.Do(load)
	e, ok := catalogs[l][key]
	return e, ok
}

// Sprintf formats the translation of format into l (English for none) with args, as fmt.Sprintf does.
func Sprintf(l Lang, format string, args ...any) string {
	if e, ok := lookup(l, format); ok && e.text != "" {
		format = e.text
	}
	return fmt.Sprintf(format, args...)
}

// T returns the translation of text, which has no arguments, into l.
func T(l Lang, text string) string {
	if e, ok := lookup(l, text); ok && e.text != "" {
		return e.text
	}
	return text
}

// N formats the form of a count n in l: one and other are the English forms (other is the key; both take the same
// arguments), args the arguments (none: n alone). The languages' plural rules decide which form a translation uses.
func N(l Lang, one, other string, n int, args ...any) string {
	if len(args) == 0 {
		args = []any{n}
	}
	format := other
	if n == 1 {
		format = one
	}
	if e, ok := lookup(l, other); ok && len(e.forms) > 0 {
		if f := e.forms[pluralForm(l, n)]; f != "" {
			format = f
		} else if f := e.forms["other"]; f != "" {
			format = f
		}
	}
	return fmt.Sprintf(format, args...)
}

// Key marks text as a key used through a variable (a table of texts): the catalog check finds it. It returns text.
func Key(text string) string { return text }

// pluralForm is the CLDR plural category of the integer n in l, of those the catalogs use ("one", "other").
func pluralForm(l Lang, n int) string {
	switch l {
	case Japanese:
		return "other"
	case French, Portuguese:
		if n == 0 || n == 1 {
			return "one"
		}
		return "other"
	}
	if n == 1 {
		return "one"
	}
	return "other"
}

// PluralForms are the forms a catalog entry of a count in l has.
func PluralForms(l Lang) []string {
	if l == Japanese {
		return []string{"other"}
	}
	return []string{"one", "other"}
}

// LoadError reports a catalog that could not be read (tests).
func LoadError() error {
	loadOnce.Do(load)
	return loadErr
}
