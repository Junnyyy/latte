// Package jstext trims and splits text by JavaScript's whitespace rules, which
// latte 0.4.1 used for `\s` and String.prototype.trim.
package jstext

import (
	"strings"
	"unicode"
)

// IsSpace reports whether JavaScript counts r as whitespace. It differs from
// unicode.IsSpace on two runes: U+FEFF is whitespace, U+0085 is not.
func IsSpace(r rune) bool {
	return r == '\ufeff' || r != '\u0085' && unicode.IsSpace(r)
}

// TrimSpace is JavaScript's String.prototype.trim.
func TrimSpace(s string) string {
	return strings.TrimFunc(s, IsSpace)
}
