package flags_test

import (
	"slices"
	"testing"

	"github.com/Junnyyy/latte/internal/flags"
)

func TestDescribe(t *testing.T) {
	tests := []struct{ in, want string }{
		{"-is", "Mac stays awake, screen can sleep"},
		{"-si", "Mac stays awake, screen can sleep"},
		{"is", "Mac stays awake, screen can sleep"},
		{"-dis", "Mac and screen stay awake"},
		{"-sdi", "Mac and screen stay awake"},
		{"-md", "custom flags -dm (display, disk)"},
		{"-imsu", "custom flags -imsu (idle, disk, system (AC), user active)"},
		{"-ims", "custom flags -ims (idle, disk, system (AC))"},
		{"", "no flags"},
		{"-xyz", "-xyz"},
		{"-iz", "-iz"},
	}
	for _, tt := range tests {
		if got := flags.Describe(tt.in); got != tt.want {
			t.Errorf("Describe(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestParse(t *testing.T) {
	tests := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"-dis", "-dis", true},
		{"si", "-is", true},
		{"", "", true},
		{"-iz", "", false},
	}
	for _, tt := range tests {
		got, ok := flags.Parse(tt.in)
		if ok != tt.wantOK || got.String() != tt.want {
			t.Errorf("Parse(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestToggle(t *testing.T) {
	set := flags.Awake.Flags
	if got := set.Toggle(flags.Display).String(); got != "-dis" {
		t.Errorf("adding d: got %q", got)
	}
	if got := set.Toggle(flags.System).String(); got != "-i" {
		t.Errorf("removing s: got %q", got)
	}
	if set.String() != "-is" {
		t.Errorf("toggle changed its input: %q", set)
	}
}

func TestFromEnv(t *testing.T) {
	tests := []struct {
		in          string
		want        string
		wantIgnored []rune
	}{
		{"-d -s", "-ds", nil},
		{" --d ", "-d", nil},
		{"", "", nil},
		{"-dxz", "-d", []rune{'x', 'z'}},
		{"d\ufeff\u3000i", "-di", nil},
		{"d\u0085i", "-di", []rune{'\u0085'}},
	}
	for _, tt := range tests {
		got, ignored := flags.FromEnv(tt.in)
		if got.String() != tt.want || !slices.Equal(ignored, tt.wantIgnored) {
			t.Errorf("FromEnv(%q) = %q, %q; want %q, %q", tt.in, got, string(ignored), tt.want, string(tt.wantIgnored))
		}
	}
}
