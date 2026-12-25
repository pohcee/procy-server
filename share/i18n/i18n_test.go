package i18n

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]Lang{
		"de": German, "de-AT": German, "DE_de": German, "fr-CA": French, "es-419": Spanish, "PT_br": Portuguese,
		"pt": Portuguese, "pt-PT": Portuguese, "ja-JP": Japanese, "it": Italian, "en-GB": English, "en": English,
		"": "", "auto": "", "nl": "", "zh-Hans": "", " de ": German, "x-de": "",
	} {
		assert.Equal(t, want, Parse(in), in)
	}
}

func TestFromAcceptLanguage(t *testing.T) {
	for in, want := range map[string]Lang{
		"de-DE,de;q=0.9,en;q=0.8":          German,
		"nl-NL,nl;q=0.9,fr;q=0.8,en;q=0.5": French,
		"en-US,en;q=0.9,de;q=0.8":          English,
		"fr;q=0.4, ja;q=0.9":               Japanese,
		"es;q=0, it":                       Italian,
		"*":                                "",
		"":                                 "",
		"nl, zh":                           "",
		"pt-BR;q=0.8, pt;q=0.8, de;q=0.8":  Portuguese, // the first of equal ones
		"de;q=bad, fr":                     French,
	} {
		assert.Equal(t, want, FromAcceptLanguage(in), in)
	}
}

func withCatalog(t *testing.T, l Lang, c map[string]entry) {
	t.Helper()
	loadOnce.Do(load)
	old := catalogs[l]
	catalogs[l] = c
	t.Cleanup(func() { catalogs[l] = old })
}

func TestSprintf(t *testing.T) {
	withCatalog(t, German, map[string]entry{
		"%s asks %s for access.": {text: "%[2]s wird von %[1]s um Zugriff gebeten."},
		"Hello":                  {text: "Hallo"},
	})
	assert.Equal(t, "sam asks pat for access.", Sprintf(English, "%s asks %s for access.", "sam", "pat"))
	assert.Equal(t, "sam asks pat for access.", Sprintf("", "%s asks %s for access.", "sam", "pat"))
	assert.Equal(t, "pat wird von sam um Zugriff gebeten.", Sprintf(German, "%s asks %s for access.", "sam", "pat"))
	assert.Equal(t, "missing: 1", Sprintf(German, "missing: %d", 1), "no entry: English")
	assert.Equal(t, "missing: 1", Sprintf(French, "missing: %d", 1), "no catalog: English")
	assert.Equal(t, "Hallo", T(German, "Hello"))
	assert.Equal(t, "Hello", T(Italian, "Hello"))
	assert.Equal(t, "100%", T(German, "100%"), "T doesn't format")
}

func TestN(t *testing.T) {
	withCatalog(t, French, map[string]entry{"%d days": {forms: map[string]string{"one": "%d jour", "other": "%d jours"}}})
	withCatalog(t, Japanese, map[string]entry{"%d days": {forms: map[string]string{"other": "%d日"}}})
	withCatalog(t, German, map[string]entry{"%d days": {forms: map[string]string{"one": "%d Tag", "other": "%d Tage"}}})
	for _, c := range []struct {
		l    Lang
		n    int
		want string
	}{
		{English, 1, "1 day"}, {English, 0, "0 days"}, {English, 2, "2 days"},
		{German, 1, "1 Tag"}, {German, 0, "0 Tage"}, {German, 3, "3 Tage"},
		{French, 0, "0 jour"}, {French, 1, "1 jour"}, {French, 2, "2 jours"},
		{Japanese, 1, "1日"}, {Japanese, 5, "5日"},
	} {
		assert.Equal(t, c.want, N(c.l, "%d day", "%d days", c.n), "%s %d", c.l, c.n)
	}
	assert.Equal(t, "1 apple", N(Italian, "%d apple", "%d apples", 1), "no translation: English")
	assert.Equal(t, "4 apples", N(Italian, "%d apple", "%d apples", 4))
	assert.Equal(t, "2 devices in acme", N(English, "%[2]d device in %[1]s", "%[2]d devices in %[1]s", 2, "acme", 2))
}

func TestVerbs(t *testing.T) {
	v, err := verbs("%s and %q, %d%% %[1]s %[4].0f")
	assert.NoError(t, err)
	assert.Equal(t, map[int]string{0: "s", 1: "q", 2: "d", 3: ".0f"}, v)
	_, err = verbs("%[1]s %[1]d")
	assert.Error(t, err)
	_, err = verbs("100%")
	assert.Error(t, err)
	assert.NoError(t, sameVerbs("%q (%s)", "„%[1]s“ (%[2]s)"))
	assert.NoError(t, sameVerbs("%s %s", "%[2]s %[1]s"))
	assert.Error(t, sameVerbs("%s %s", "%s"))
	assert.Error(t, sameVerbs("%s", "%d"))
	assert.Error(t, sameVerbs("%s", "%q"), "only a %q may become a %s")
	assert.Error(t, sameVerbs("%s", "%s %s"))
}
