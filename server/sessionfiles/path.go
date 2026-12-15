package sessionfiles

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// maxPath is the longest path that is taken, in bytes; that of Linux.
const maxPath = 4096

// Path is a path or a name on a device: any bytes, which most devices mean as UTF-8. In JSON, a byte that isn't UTF-8
// is written as the lone surrogate U+DC00 + byte (as Python does), so that a name survives the way to the browser and
// back.
type Path string

const (
	surrogateByte = 0xDC00
	hexDigits     = "0123456789abcdef"
)

func (p Path) MarshalJSON() ([]byte, error) {
	s := string(p)
	b := make([]byte, 1, len(s)+2)
	b[0] = '"'
	for len(s) > 0 {
		n := 0
		for n < len(s) {
			r, size := utf8.DecodeRuneInString(s[n:])
			if r == utf8.RuneError && size == 1 {
				break
			}
			n += size
		}
		valid, err := json.Marshal(s[:n])
		if err != nil {
			return nil, err
		}
		b = append(b, valid[1:len(valid)-1]...)
		if s = s[n:]; len(s) > 0 {
			b = append(b, `\udc`...)
			b = append(b, hexDigits[s[0]>>4], hexDigits[s[0]&0xf])
			s = s[1:]
		}
	}
	return append(b, '"'), nil
}

// UnmarshalJSON gets a valid JSON value from the json package.
func (p *Path) UnmarshalJSON(data []byte) error {
	if len(data) < 2 || data[0] != '"' {
		return errors.New("a path must be a string")
	}
	data = data[1 : len(data)-1]
	b := make([]byte, 0, len(data))
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			b = append(b, data[i])
			continue
		}
		i++
		switch data[i] {
		case 'b':
			b = append(b, '\b')
		case 'f':
			b = append(b, '\f')
		case 'n':
			b = append(b, '\n')
		case 'r':
			b = append(b, '\r')
		case 't':
			b = append(b, '\t')
		case 'u':
			r := hex4(data[i+1:])
			i += 4
			if r >= surrogateByte+utf8.RuneSelf && r <= surrogateByte+0xff {
				b = append(b, byte(r-surrogateByte))
				continue
			}
			if utf16.IsSurrogate(r) && i+6 < len(data) && data[i+1] == '\\' && data[i+2] == 'u' {
				if both := utf16.DecodeRune(r, hex4(data[i+3:])); both != unicode.ReplacementChar {
					r = both
					i += 6
				}
			}
			b = utf8.AppendRune(b, r)
		default: // the character itself
			b = append(b, data[i])
		}
	}
	*p = Path(b)
	return nil
}

// hex4 reads four hex digits, which the json package has checked.
func hex4(b []byte) rune {
	n, _ := strconv.ParseUint(string(b[:4]), 16, 32)
	return rune(n) //nolint:gosec // 16 bits
}

// Text is the path for logs: bytes that aren't UTF-8 are written as \xNN.
func (p Path) Text() string {
	if utf8.ValidString(string(p)) {
		return string(p)
	}
	var b strings.Builder
	for s := string(p); len(s) > 0; {
		r, n := utf8.DecodeRuneInString(s)
		if r == utf8.RuneError && n == 1 {
			fmt.Fprintf(&b, `\x%02x`, s[0])
		} else {
			b.WriteString(s[:n])
		}
		s = s[n:]
	}
	return b.String()
}

func (p Path) base() string { return path.Base(string(p)) }

// check refuses what can't be the path of something to change or transfer: these are absolute (also on Windows, as
// "/C:/Users") and end in a name.
func (p Path) check() error {
	if err := p.checkText(); err != nil {
		return err
	}
	if !strings.HasPrefix(string(p), "/") {
		return badRequest("The path must start with “/”.")
	}
	if name := string(p[strings.LastIndexByte(string(p), '/')+1:]); name == "" || name == "." || name == ".." {
		return badRequest("The name is missing.")
	}
	return nil
}

func (p Path) checkText() error {
	switch {
	case len(p) > maxPath:
		return badRequest("The path is too long.")
	case strings.IndexByte(string(p), 0) >= 0:
		return badRequest("A path can't contain a NUL character.")
	}
	return nil
}

// cut shortens s to at most n bytes, at the end of a character if it is UTF-8.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for i := n; i > n-utf8.UTFMax && i > 0; i-- {
		if utf8.RuneStart(s[i]) {
			return s[:i]
		}
	}
	return s[:n]
}

// maxDownloadName is in bytes: what file systems take, with room for " (1)" of a browser.
const maxDownloadName = 240

// DownloadName is the name a browser saves a file under: without a path, and without characters that control text or
// hide what the name is (such as those that reverse "gpj.exe").
func (p Path) DownloadName() string {
	s := string(p)
	s = s[strings.LastIndexAny(s, `/\`)+1:]
	s = strings.Map(func(r rune) rune {
		switch {
		case r == utf8.RuneError:
			return '_'
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029':
			return -1
		}
		return r
	}, s)
	if len(s) > maxDownloadName {
		// the extension says what it is
		ext := path.Ext(s)
		if len(ext) > 20 {
			ext = ""
		}
		s = cut(s, maxDownloadName-len(ext)) + ext
	}
	if strings.Trim(s, ". ") == "" {
		return "download"
	}
	return s
}

// ContentDisposition is the header that makes a browser save the response as name.
func ContentDisposition(name string) string {
	var plain, encoded strings.Builder
	for _, r := range name {
		if r < ' ' || r > '~' || strings.ContainsRune(`"\%;`, r) {
			r = '_'
		}
		plain.WriteRune(r)
	}
	for i := range len(name) {
		c := name[i]
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || strings.IndexByte("-._~", c) >= 0 {
			encoded.WriteByte(c)
		} else {
			fmt.Fprintf(&encoded, "%%%02X", c)
		}
	}
	return `attachment; filename="` + plain.String() + `"; filename*=UTF-8''` + encoded.String()
}
