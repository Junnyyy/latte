package caffeinate

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Junnyyy/latte/internal/jstext"
)

var units = map[byte]time.Duration{'s': time.Second, 'm': time.Minute, 'h': time.Hour}

// ParseDuration reads a duration such as "30m", "2h", or "90s", as 0.4.1's
// /^(\d+)\s*(s|m|h)$/i did after trim(): ASCII digits, optional JavaScript
// whitespace, and one ASCII unit letter in either case.
// Its errors are messages for people.
func ParseDuration(s string) (time.Duration, error) {
	trimmed := jstext.TrimSpace(s)
	if trimmed == "" {
		return 0, errors.New("Duration cannot be empty")
	}
	invalid := errors.New(`Invalid duration "` + s + `". Use a number followed by s, m, or h (e.g. 30m, 2h, 90s)`)
	digits := strings.TrimRightFunc(trimmed, func(r rune) bool { return r < '0' || r > '9' })
	suffix := strings.TrimLeftFunc(trimmed[len(digits):], jstext.IsSpace)
	if len(suffix) != 1 || strings.ContainsFunc(digits, func(r rune) bool { return r < '0' || r > '9' }) {
		return 0, invalid
	}
	unit, ok := units[suffix[0]|0x20]
	if digits == "" || !ok {
		return 0, invalid
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, invalid
	}
	if n <= 0 {
		return 0, errors.New("Duration must be greater than zero")
	}
	if n > int64(time.Duration(1<<63-1)/unit) {
		return 0, invalid
	}
	return time.Duration(n) * unit, nil
}

// FormatDuration writes whole seconds for people: "30m", "1h 2m 3s", or "0s".
func FormatDuration(d time.Duration) string {
	total := int64(d / time.Second)
	if total <= 0 {
		return "0s"
	}
	var parts []string
	if h := total / 3600; h > 0 {
		parts = append(parts, fmt.Sprintf("%dh", h))
	}
	if m := total % 3600 / 60; m > 0 {
		parts = append(parts, fmt.Sprintf("%dm", m))
	}
	if s := total % 60; s > 0 {
		parts = append(parts, fmt.Sprintf("%ds", s))
	}
	return strings.Join(parts, " ")
}

// DescribeEnd says how a session ends: "2h", "until Cursor exits", or
// "2h or until Cursor exits". It reports false for a session that runs until
// it is stopped.
func DescribeEnd(timeout time.Duration, watching *Target) (string, bool) {
	var parts []string
	if timeout > 0 {
		parts = append(parts, FormatDuration(timeout))
	}
	if watching != nil {
		parts = append(parts, "until "+watching.Name+" exits")
	}
	return strings.Join(parts, " or "), len(parts) > 0
}
