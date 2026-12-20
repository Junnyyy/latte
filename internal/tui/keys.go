package tui

import (
	"strconv"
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
				if b[2] == '[' {
					// The Linux console sends F1 to F5 as ESC [ [ A to ESC [ [ E.
					n = 3
				}
				for n < len(b) && (b[n] < 0x40 || b[n] > 0x7e) && b[n] != '$' {
					n++
				}
			}
			seq := b[:min(n+1, len(b))]
			if seq[len(seq)-1] == 'u' {
				keys = append(keys, kittyKey(string(seq[2:len(seq)-1])))
			} else {
				keys = append(keys, key{kind: csiKind(seq)})
			}
			b = b[len(seq):]
			continue
		case c == 0x1b && len(b) > 3 && b[1] == 0x1b && (b[2] == '[' || b[2] == 'O'):
			// Ink read ESC before an escape sequence as Option held with that key.
			b = b[1:]
			continue
		case c == 0x1b && len(b) > 1 && b[1] != 0x1b:
			k, size := optionKey(b[1:])
			keys = append(keys, k)
			b = b[1+size:]
			continue
		case c == 0x1b:
			keys = append(keys, key{kind: keyEscape})
		case c == '\r':
			keys = append(keys, key{kind: keyEnter})
		case c == 0x7f || c == '\b':
			keys = append(keys, key{kind: keyBackspace})
		case c == 0x03:
			keys = append(keys, key{kind: keyCtrlC})
		case c <= 0x1a && c != '\t' && c != '\n':
			// Ink passed Ctrl+letter on as the letter, so Ctrl-X stops a session.
			keys = append(keys, key{kind: keyRune, r: rune(c) + 0x60})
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

// kittyKey reads a kitty keyboard report, codepoint[;modifiers[:event]][;text],
// as Ink 6.8's parseKittyKeypress and useInput passed it on.
func kittyKey(report string) key {
	fields := strings.Split(report, ";")
	code, err := strconv.Atoi(fields[0])
	if err != nil || code > utf8.MaxRune || code >= 0xd800 && code <= 0xdfff {
		return key{kind: keyOther}
	}
	ctrl := false
	if len(fields) > 1 {
		modifiers, _, _ := strings.Cut(fields[1], ":")
		m, _ := strconv.Atoi(modifiers)
		ctrl = (m-1)&4 != 0
	}
	switch {
	case code == 13:
		return key{kind: keyEnter}
	case code == 27:
		return key{kind: keyEscape}
	case code == 8 || code == 127:
		return key{kind: keyBackspace}
	case code == 9 || code >= 57358 && code <= 57454:
		return key{kind: keyOther}
	case code >= 1 && code <= 26:
		if !ctrl || code == 3 {
			return key{kind: keyOther}
		}
		return key{kind: keyRune, r: rune(code) + 0x60}
	}
	text := string(rune(code))
	if len(fields) > 2 {
		text = ""
		for _, part := range strings.Split(fields[2], ":") {
			r, err := strconv.Atoi(part)
			if err != nil || r > utf8.MaxRune || r >= 0xd800 && r <= 0xdfff {
				r = '?'
			}
			text += string(rune(r))
		}
	}
	r, size := utf8.DecodeRuneInString(text)
	if size != len(text) || ctrl && r == 'c' {
		// Ink exited on Ctrl-C only for the byte 0x03, and useInput held back
		// a c with Ctrl, so a kitty Ctrl-C did nothing.
		return key{kind: keyOther}
	}
	return key{kind: keyRune, r: r}
}

// optionKey reads the key after ESC, as Option+key sends it on macOS. Ink
// treated Option+Delete as Delete and Option+Return as Return, and passed any
// other printable key on without the ESC, so Option-X acts as x.
func optionKey(b []byte) (key, int) {
	switch b[0] {
	case 0x7f, '\b':
		return key{kind: keyBackspace}, 1
	case '\r':
		return key{kind: keyEnter}, 1
	}
	r, size := utf8.DecodeRune(b)
	if r == utf8.RuneError || r < 0x20 || r == 0x7f {
		return key{kind: keyOther}, size
	}
	return key{kind: keyRune, r: r}, size
}
