package remotedesktop

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strconv"
	"unicode/utf8"
)

// The Guacamole protocol: instructions such as "5.mouse,1.3,2.17,1.1;". A length counts characters, not bytes.

// maxInstruction is far more than guacd sends (about 8 KiB) or accepts.
const maxInstruction = 256 << 10

var errBadInstruction = errors.New("not a valid Guacamole instruction")

// appendInstruction adds an instruction of these elements, the opcode first.
func appendInstruction(b []byte, elements ...string) []byte {
	for i, e := range elements {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendInt(b, int64(utf8.RuneCountInString(e)), 10)
		b = append(b, '.')
		b = append(b, e...)
	}
	return append(b, ';')
}

// nextElement reads one element of b. rest starts after its terminator, which is ',' or ';'. ok is false if b is not
// complete or not valid.
func nextElement(b []byte) (element []byte, last bool, rest []byte, ok bool) {
	dot := bytes.IndexByte(b[:min(len(b), 8)], '.')
	if dot < 1 {
		return nil, false, nil, false
	}
	n := 0
	for _, c := range b[:dot] {
		if c < '0' || c > '9' {
			return nil, false, nil, false
		}
		n = 10*n + int(c-'0')
	}
	b = b[dot+1:]
	end := 0
	for ; n > 0; n-- {
		if end >= len(b) {
			return nil, false, nil, false
		}
		if b[end] < utf8.RuneSelf {
			end++
			continue
		}
		r, size := utf8.DecodeRune(b[end:])
		if r == utf8.RuneError && size <= 1 {
			return nil, false, nil, false
		}
		end += size
	}
	if end >= len(b) || b[end] != ',' && b[end] != ';' {
		return nil, false, nil, false
	}
	return b[:end], b[end] == ';', b[end+1:], true
}

// splitInstruction reads the first instruction of b, which must be complete.
func splitInstruction(b []byte) (elements []string, rest []byte, err error) {
	for {
		e, last, r, ok := nextElement(b)
		if !ok {
			return nil, nil, errBadInstruction
		}
		elements, b = append(elements, string(e)), r
		if last {
			return elements, b, nil
		}
	}
}

// instructionReader reads instructions from a stream.
type instructionReader struct {
	r   *bufio.Reader
	raw []byte
}

func newInstructionReader(r io.Reader) *instructionReader {
	return &instructionReader{r: bufio.NewReaderSize(r, 32<<10)}
}

// next returns the next instruction as it was sent, and its opcode. raw is valid until the next call.
func (r *instructionReader) next() (raw []byte, opcode string, err error) {
	r.raw = r.raw[:0]
	for first := true; ; first = false {
		n := 0
		for digits := 0; ; digits++ {
			c, err := r.byte()
			if err != nil {
				return nil, "", err
			}
			if c == '.' && digits > 0 {
				break
			}
			if c < '0' || c > '9' || digits > 6 {
				return nil, "", errBadInstruction
			}
			n = 10*n + int(c-'0')
		}
		if n > maxInstruction {
			return nil, "", errBadInstruction
		}
		start := len(r.raw)
		for ; n > 0; n-- {
			c, err := r.byte()
			if err != nil {
				return nil, "", err
			}
			for more := continuation(c); more > 0; more-- {
				if _, err := r.byte(); err != nil {
					return nil, "", err
				}
			}
		}
		if first {
			opcode = string(r.raw[start:])
		}
		switch c, err := r.byte(); {
		case err != nil:
			return nil, "", err
		case c == ';':
			return r.raw, opcode, nil
		case c != ',':
			return nil, "", errBadInstruction
		}
	}
}

// continuation is how many bytes follow the first one of a UTF-8 character.
func continuation(c byte) int {
	switch {
	case c >= 0xf0:
		return 3
	case c >= 0xe0:
		return 2
	case c >= 0xc0:
		return 1
	}
	return 0
}

func (r *instructionReader) byte() (byte, error) {
	if len(r.raw) >= maxInstruction {
		return 0, errBadInstruction
	}
	c, err := r.r.ReadByte()
	if err == nil {
		r.raw = append(r.raw, c)
	}
	return c, err
}
