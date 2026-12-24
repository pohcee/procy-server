package canvas

import (
	"fmt"
	"unicode/utf8"
)

// maxElements is more than any instruction that the canvas reads has.
const maxElements = 16

// split reads the first instruction of p, such as "4.size,1.0,4.1920,4.1080;". A length counts characters, not bytes.
// The elements point into p.
func split(p []byte, el [][]byte) ([][]byte, []byte, error) {
	for {
		dot := 0
		n := 0
		for ; dot < len(p) && p[dot] != '.'; dot++ {
			c := p[dot]
			if c < '0' || c > '9' || dot >= 9 {
				return nil, nil, fmt.Errorf("%w: not an instruction", ErrInvalid)
			}
			n = 10*n + int(c-'0')
		}
		if dot == 0 || dot >= len(p) {
			return nil, nil, fmt.Errorf("%w: not an instruction", ErrInvalid)
		}
		p = p[dot+1:]
		end := 0
		for ; n > 0; n-- {
			if end >= len(p) {
				return nil, nil, fmt.Errorf("%w: an instruction that ends early", ErrInvalid)
			}
			if p[end] < utf8.RuneSelf {
				end++
				continue
			}
			r, size := utf8.DecodeRune(p[end:])
			if r == utf8.RuneError && size <= 1 {
				return nil, nil, fmt.Errorf("%w: not UTF-8", ErrInvalid)
			}
			end += size
		}
		if end >= len(p) || p[end] != ',' && p[end] != ';' {
			return nil, nil, fmt.Errorf("%w: an instruction that ends early", ErrInvalid)
		}
		if len(el) < maxElements {
			el = append(el, p[:end])
		}
		last := p[end] == ';'
		p = p[end+1:]
		if last {
			return el, p, nil
		}
	}
}

// ints reads the elements as integers into the pointers, which must be as many.
func ints(el [][]byte, to ...*int) error {
	if len(el) != len(to) {
		return fmt.Errorf("%w: %d values where %d are expected", ErrInvalid, len(el), len(to))
	}
	for i, e := range el {
		v, ok := atoi(e)
		if !ok {
			return fmt.Errorf("%w: not a number", ErrInvalid)
		}
		*to[i] = v
	}
	return nil
}

// atoi reads a decimal integer of at most 9 digits: more than any coordinate, and safe to add.
func atoi(b []byte) (int, bool) {
	negative := len(b) > 0 && b[0] == '-'
	if negative {
		b = b[1:]
	}
	if len(b) == 0 || len(b) > 9 {
		return 0, false
	}
	v := 0
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		v = 10*v + int(c-'0')
	}
	if negative {
		v = -v
	}
	return v, true
}
