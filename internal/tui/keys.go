package tui

import "unicode/utf8"

type keyKind uint8

const (
	keyRune keyKind = iota
	keyEnter
	keyEscape
	keyBackspace
	keyCtrlC
	keyOther // arrows, function keys, other control keys: they only dismiss an error
)

type key struct {
	kind keyKind
	r    rune // keyRune
}

func (k key) text() string {
	if k.kind != keyRune {
		return ""
	}
	return string(k.r)
}

// decode splits one read from a raw-mode terminal into keys, one per
// keypress. An escape sequence such as an arrow key is one keyOther; a lone
// ESC is keyEscape.
func decode(b []byte) []key {
	var keys []key
	for len(b) > 0 {
		c := b[0]
		switch {
		case c == 0x1b && len(b) > 2 && (b[1] == '[' || b[1] == 'O'):
			n := 2
			if b[1] == '[' {
				for n < len(b) && (b[n] < 0x40 || b[n] > 0x7e) {
					n++
				}
			}
			keys = append(keys, key{kind: keyOther})
			b = b[min(n+1, len(b)):]
			continue
		case c == 0x1b && len(b) > 1 && b[1] != 0x1b:
			keys = append(keys, key{kind: keyOther}) // meta + key
			b = b[2:]
			continue
		case c == 0x1b:
			keys = append(keys, key{kind: keyEscape})
		case c == '\r':
			keys = append(keys, key{kind: keyEnter})
		case c == 0x7f || c == '\b':
			keys = append(keys, key{kind: keyBackspace})
		case c == 0x03:
			keys = append(keys, key{kind: keyCtrlC})
		case c < 0x20:
			keys = append(keys, key{kind: keyOther})
		default:
			r, size := utf8.DecodeRune(b)
			if r == utf8.RuneError {
				keys = append(keys, key{kind: keyOther})
			} else {
				keys = append(keys, key{kind: keyRune, r: r})
			}
			b = b[size:]
			continue
		}
		b = b[1:]
	}
	return keys
}
