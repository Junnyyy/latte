package tui

import (
	"strings"
	"unicode/utf8"
)

type keyKind uint8

const (
	keyRune keyKind = iota
	keyEnter
	keyEscape
	keyBackspace
	keyCtrlC
	keyOther
)

type key struct {
	kind keyKind
	r    rune
}

func (k key) text() string {
	if k.kind != keyRune {
		return ""
	}
	return string(k.r)
}

func decode(b []byte) []key {
	var keys []key
	for len(b) > 0 {
		c := b[0]
		switch {
		case c == 0x1b && len(b) > 2 && (b[1] == '[' || b[1] == 'O'):
			n := 2
			if b[1] == '[' {
				for n < len(b) && (b[n] < 0x40 || b[n] > 0x7e) && b[n] != '$' {
					n++
				}
			}
			keys = append(keys, key{kind: csiKind(b[:min(n+1, len(b))])})
			b = b[min(n+1, len(b)):]
			continue
		case c == 0x1b && len(b) > 1 && b[1] != 0x1b:
			keys = append(keys, key{kind: metaKind(b[1])})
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

// csiKind names an escape sequence as Ink 6.8 did: Forward Delete, in any of
// its xterm, rxvt, or modified forms, erases like Backspace.
func csiKind(seq []byte) keyKind {
	if len(seq) < 4 || seq[1] != '[' || !strings.ContainsRune("~$^", rune(seq[len(seq)-1])) {
		return keyOther
	}
	param, _, _ := strings.Cut(string(seq[2:len(seq)-1]), ";")
	if param == "3" {
		return keyBackspace
	}
	return keyOther
}

// metaKind names ESC followed by one key, as Option+key sends it on macOS.
// Ink treated Option+Delete as Delete and Option+Return as Return.
func metaKind(b byte) keyKind {
	switch b {
	case 0x7f, '\b':
		return keyBackspace
	case '\r':
		return keyEnter
	}
	return keyOther
}
