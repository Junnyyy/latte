package jstext

import "testing"

// The whitespace JavaScript's /\s/ matches, from ECMA-262 WhiteSpace and
// LineTerminator with Unicode 15 Zs.
var jsSpaces = []rune{
	'\t', '\n', '\v', '\f', '\r', ' ', '\u00a0', '\u1680',
	'\u2000', '\u2001', '\u2002', '\u2003', '\u2004', '\u2005', '\u2006',
	'\u2007', '\u2008', '\u2009', '\u200a', '\u2028', '\u2029', '\u202f',
	'\u205f', '\u3000', '\ufeff',
}

func TestIsSpaceMatchesJavaScript(t *testing.T) {
	want := map[rune]bool{}
	for _, r := range jsSpaces {
		want[r] = true
	}
	for r := rune(0); r <= 0x10ffff; r++ {
		if IsSpace(r) != want[r] {
			t.Errorf("IsSpace(%U) = %v, want %v", r, IsSpace(r), want[r])
		}
	}
}

func TestTrimSpace(t *testing.T) {
	if got := TrimSpace("\ufeff 12\u0085\u3000"); got != "12\u0085" {
		t.Errorf("TrimSpace = %q", got)
	}
}
