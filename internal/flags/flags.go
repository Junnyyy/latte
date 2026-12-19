// Package flags names caffeinate's assertion flags and the presets latte offers.
package flags

import (
	"strings"

	"github.com/Junnyyy/latte/internal/jstext"
)

// Flag is one caffeinate assertion flag. The bits run in letter order, so
// iterating a Set from the low bit up yields sorted letters.
type Flag uint8

const (
	Display Flag = 1 << iota // -d
	Idle                     // -i
	Disk                     // -m
	System                   // -s
	User                     // -u
)

// All lists every flag in letter order.
var All = [...]Flag{Display, Idle, Disk, System, User}

var letters = [...]struct {
	flag        Flag
	letter      rune
	description string
}{
	{Display, 'd', "display"},
	{Idle, 'i', "idle"},
	{Disk, 'm', "disk"},
	{System, 's', "system (AC)"},
	{User, 'u', "user active"},
}

// Letters is the human list of flag letters, "d, i, m, s, u".
const Letters = "d, i, m, s, u"

// Letter is the flag's caffeinate letter.
func (f Flag) Letter() rune {
	for _, l := range letters {
		if l.flag == f {
			return l.letter
		}
	}
	return '?'
}

// Description is the flag's short name for people, e.g. "display".
func (f Flag) Description() string {
	for _, l := range letters {
		if l.flag == f {
			return l.description
		}
	}
	return ""
}

// FromLetter returns the flag a caffeinate letter names.
func FromLetter(r rune) (Flag, bool) {
	for _, l := range letters {
		if l.letter == r {
			return l.flag, true
		}
	}
	return 0, false
}

// Set is a set of flags.
type Set uint8

// Has reports whether f is in the set.
func (s Set) Has(f Flag) bool { return s&Set(f) != 0 }

// Toggle adds f when it is missing and removes it when it is present.
func (s Set) Toggle(f Flag) Set { return s ^ Set(f) }

// With adds f.
func (s Set) With(f Flag) Set { return s | Set(f) }

// String is the caffeinate argument for the set, e.g. "-dis", or "" when empty.
func (s Set) String() string {
	if s == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteByte('-')
	for _, f := range All {
		if s.Has(f) {
			b.WriteRune(f.Letter())
		}
	}
	return b.String()
}

// Parse reads flag letters, with or without one leading dash.
// It reports false when any letter is unknown.
func Parse(s string) (Set, bool) {
	var set Set
	for _, r := range strings.TrimPrefix(s, "-") {
		f, ok := FromLetter(r)
		if !ok {
			return 0, false
		}
		set = set.With(f)
	}
	return set, true
}

// FromEnv reads a LATTE_FLAGS value. Dashes and whitespace are dropped.
// Any other unknown character is returned in ignored, in order.
func FromEnv(v string) (set Set, ignored []rune) {
	for _, r := range v {
		if r == '-' || jstext.IsSpace(r) {
			continue
		}
		if f, ok := FromLetter(r); ok {
			set = set.With(f)
		} else {
			ignored = append(ignored, r)
		}
	}
	return set, ignored
}

// Preset is a flag set latte offers by name.
type Preset struct {
	Flags   Set
	Summary string
}

var (
	Awake  = Preset{Set(Idle | System), "Mac stays awake, screen can sleep"}
	Screen = Preset{Set(Display | Idle | System), "Mac and screen stay awake"}
)

// LidNote follows a preset start. No preset holds a lid-close assertion, and
// caffeinate has none to offer.
const LidNote = "Closing the lid can still sleep your Mac."

// Describe names a caffeinate flag string such as "-is" for people. A set equal
// to a preset reads as that preset's summary, in any order. Any other set reads
// as "custom flags -dm (display, disk)". A string with an unknown letter is
// returned unchanged.
func Describe(flagString string) string {
	set, ok := Parse(flagString)
	if !ok {
		return flagString
	}
	for _, p := range [...]Preset{Awake, Screen} {
		if p.Flags == set {
			return p.Summary
		}
	}
	if set == 0 {
		return "no flags"
	}
	var names []string
	for _, f := range All {
		if set.Has(f) {
			names = append(names, f.Description())
		}
	}
	return "custom flags " + set.String() + " (" + strings.Join(names, ", ") + ")"
}
