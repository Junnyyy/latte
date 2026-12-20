package caffeinate_test

import (
	"testing"
	"time"

	"github.com/Junnyyy/latte/internal/caffeinate"
)

func TestParseDuration(t *testing.T) {
	tests := []struct {
		in      string
		want    time.Duration
		wantErr string
	}{
		{"90s", 90 * time.Second, ""},
		{"30m", 30 * time.Minute, ""},
		{"2h", 2 * time.Hour, ""},
		{"30M", 30 * time.Minute, ""},
		{" 5 m ", 5 * time.Minute, ""},
		{"30x", 0, `Invalid duration "30x". Use a number followed by s, m, or h (e.g. 30m, 2h, 90s)`},
		{"abc", 0, `Invalid duration "abc". Use a number followed by s, m, or h (e.g. 30m, 2h, 90s)`},
		{"-5m", 0, `Invalid duration "-5m". Use a number followed by s, m, or h (e.g. 30m, 2h, 90s)`},
		{"", 0, "Duration cannot be empty"},
		{"0m", 0, "Duration must be greater than zero"},
		{"\ufeff5\u3000m", 5 * time.Minute, ""},
		{"1\u017f", 0, `Invalid duration "1` + "\u017f" + `". Use a number followed by s, m, or h (e.g. 30m, 2h, 90s)`},
		{"5\u0085m", 0, `Invalid duration "5` + "\u0085" + `m". Use a number followed by s, m, or h (e.g. 30m, 2h, 90s)`},
		{"5mm", 0, `Invalid duration "5mm". Use a number followed by s, m, or h (e.g. 30m, 2h, 90s)`},
		{"1a2m", 0, `Invalid duration "1a2m". Use a number followed by s, m, or h (e.g. 30m, 2h, 90s)`},
	}
	for _, tt := range tests {
		got, err := caffeinate.ParseDuration(tt.in)
		gotErr := ""
		if err != nil {
			gotErr = err.Error()
		}
		if got != tt.want || gotErr != tt.wantErr {
			t.Errorf("ParseDuration(%q) = %v, %q; want %v, %q", tt.in, got, gotErr, tt.want, tt.wantErr)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		secs int
		want string
	}{
		{45, "45s"},
		{1800, "30m"},
		{7200, "2h"},
		{3720, "1h 2m"},
		{125, "2m 5s"},
		{3723, "1h 2m 3s"},
		{0, "0s"},
	}
	for _, tt := range tests {
		if got := caffeinate.FormatDuration(time.Duration(tt.secs) * time.Second); got != tt.want {
			t.Errorf("FormatDuration(%ds) = %q, want %q", tt.secs, got, tt.want)
		}
	}
}

func TestDescribeEnd(t *testing.T) {
	cursor := &caffeinate.Target{PID: 123, Name: "Cursor"}
	tests := []struct {
		timeout  time.Duration
		watching *caffeinate.Target
		want     string
		wantOK   bool
	}{
		{2 * time.Hour, nil, "2h", true},
		{0, cursor, "until Cursor exits", true},
		{2 * time.Hour, cursor, "2h or until Cursor exits", true},
		{0, nil, "", false},
	}
	for _, tt := range tests {
		got, ok := caffeinate.DescribeEnd(tt.timeout, tt.watching)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("DescribeEnd(%v, %v) = %q, %v; want %q, %v", tt.timeout, tt.watching, got, ok, tt.want, tt.wantOK)
		}
	}
}
