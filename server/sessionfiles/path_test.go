package sessionfiles

import (
	"encoding/json"
	"mime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPathJSON(t *testing.T) {
	for in, want := range map[string]string{
		"":                     `""`,
		"/home/ä/名 \U0001F600": "\"/home/ä/名 \U0001F600\"",
		"a\"\\\n\x01<":         `"a\"\\\n\u0001\u003c"`,
		"a\xffb":               `"a\udcffb"`,
		"\xed\xb2\x80":         `"\udced\udcb2\udc80"`, // an encoded surrogate isn't UTF-8 either
		"caf\xe9":              `"caf\udce9"`,
		"\ufffd":               "\"\ufffd\"",
	} {
		b, err := json.Marshal(Path(in))
		require.NoError(t, err)
		assert.Equal(t, want, string(b))
		var back Path
		require.NoError(t, json.Unmarshal(b, &back))
		assert.Equal(t, in, string(back))
	}
	for in, want := range map[string]string{
		`"\ud83d\ude00"`:     "\U0001F600",
		`"\uDCFF\uDCe9"`:     "\xff\xe9",
		`"\u00E9\/\b\f\r\t"`: "é/\b\f\r\t",
		`"\ud83d"`:           "\ufffd",
		`"\ud83dx"`:          "\ufffdx",
		`"\udc00"`:           "\ufffd", // not a byte that needs this: would be NUL
		`"\udc41"`:           "\ufffd",
		`"\\udcff"`:          `\udcff`,
	} {
		var p Path
		require.NoError(t, json.Unmarshal([]byte(in), &p), in)
		assert.Equal(t, want, string(p), in)
	}
	for _, in := range []string{`1`, `{}`, `["a"]`} {
		var p Path
		assert.Error(t, json.Unmarshal([]byte(in), &p))
	}
}

func FuzzPathJSON(f *testing.F) {
	f.Add("a\xff\"\\\u2028")
	f.Fuzz(func(t *testing.T, s string) {
		b, err := json.Marshal(struct{ P Path }{Path(s)})
		require.NoError(t, err)
		var back struct{ P Path }
		require.NoError(t, json.Unmarshal(b, &back))
		require.Equal(t, s, string(back.P))
	})
}

func TestPathCheck(t *testing.T) {
	for _, p := range []Path{"/a", "/a/b c", "/C:/Users/x", "/a/\xff", "/a/...", "/a/../b"} {
		assert.NoError(t, p.check(), p)
	}
	for _, p := range []Path{"", "/", "a", "./a", "/a/", "/a/.", "/a/..", "/a\x00b", Path("/" + strings.Repeat("a", maxPath))} {
		assert.Error(t, p.check(), p)
	}
	assert.Equal(t, `/a\xff/ä`, Path("/a\xff/ä").Text())
}

func TestDownloadName(t *testing.T) {
	for in, want := range map[string]string{
		"/a/b.txt":                              "b.txt",
		"/a/..\\..\\evil.exe":                   "evil.exe",
		"/a/x\r\nSet-Cookie: a=b":               "xSet-Cookie: a=b",
		"/a/photo\u202egpj.exe":                 "photogpj.exe",
		"/a/\xff\xfe.txt":                       "__.txt",
		"/a/...":                                "download",
		"/a/\u200b":                             "download",
		"/a/Größe \"1\".pdf":                    `Größe "1".pdf`,
		"/" + strings.Repeat("é", 200) + ".tar": strings.Repeat("é", 118) + ".tar",
	} {
		assert.Equal(t, want, Path(in).DownloadName())
	}
	for _, name := range []string{"b.txt", `a"; filename="evil.exe`, "Größe 100%.pdf", `a\b`, "a;b", "<script>"} {
		h := ContentDisposition(name)
		assert.NotContains(t, h, "\n")
		for _, c := range h {
			assert.Less(t, c, rune(0x7f))
		}
		kind, params, err := mime.ParseMediaType(h)
		require.NoError(t, err, h)
		assert.Equal(t, "attachment", kind)
		assert.Equal(t, name, params["filename"])
		assert.Len(t, params, 1)
	}
}
