package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Junnyyy/latte/internal/caffeinate"
	"github.com/Junnyyy/latte/internal/flags"
)

// sgr is one text style: the code that turns it on and the one that turns it off.
type sgr struct{ on, off string }

var (
	bold   = sgr{"1", "22"}
	dim    = sgr{"2", "22"}
	red    = sgr{"31", "39"}
	green  = sgr{"32", "39"}
	yellow = sgr{"33", "39"}
	cyan   = sgr{"36", "39"}
)

// span is text in a stack of styles, outermost first.
type span struct {
	text   string
	styles []sgr
}

func styled(text string, styles ...sgr) span { return span{text, styles} }

type line []span

// render writes lines as Ink does: between two spans it turns off, innermost
// first, each style the next span lacks, then turns on each style it adds.
// Adjacent spans in the same styles therefore share one run of codes.
func render(lines []line, color bool) string {
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		var current []sgr
		for _, s := range l {
			if s.text == "" {
				continue
			}
			if color {
				b.WriteString(transition(current, s.styles))
			}
			current = s.styles
			b.WriteString(s.text)
		}
		if color {
			b.WriteString(transition(current, nil))
		}
	}
	return b.String()
}

func transition(from, to []sgr) string {
	var b strings.Builder
	for _, s := range slices.Backward(from) {
		if !slices.Contains(to, s) {
			b.WriteString("\x1b[" + s.off + "m")
		}
	}
	for _, s := range to {
		if !slices.Contains(from, s) {
			b.WriteString("\x1b[" + s.on + "m")
		}
	}
	return b.String()
}

// action is one key in a row of keys, such as "[o] on".
type action struct {
	key, label string
	dim        bool
	toggled    *bool
}

func keyRow(as ...action) line {
	var l line
	for i, a := range as {
		if i > 0 {
			l = append(l, styled("  "))
		}
		k := styled("["+a.key+"]", bold, cyan)
		if a.dim {
			k = styled("["+a.key+"]", dim)
		}
		l = append(l, k, styled(" "+a.label, dim))
		if a.toggled != nil {
			l = append(l, toggle(*a.toggled))
		}
	}
	return l
}

func toggle(on bool) span {
	if on {
		return styled(" ●", green)
	}
	return styled(" ○", dim)
}

// view lays the dashboard out as Ink did: a one-column left margin, a blank
// line between sections, and keys two columns apart.
func view(m *model) []line {
	lines := []line{{styled("☕ latte", bold)}, nil}
	lines = append(lines, statusLines(m.session)...)

	if m.err != "" {
		lines = append(lines, nil, line{styled(m.err, red)})
	}

	if m.mode == modeTimed || m.mode == modeWhile {
		label, hint := "Duration:", "e.g. 30m, 2h, 90s"
		if m.mode == modeWhile {
			label, hint = "Stay awake while:", "An app name or PID, e.g. claude, cursor, 4242"
		}
		lines = append(lines, nil,
			line{styled(label + " "), styled(m.prompt.value, bold), styled(" "), styled("█", dim)},
			line{styled(hint, dim)})
		if m.prompt.refusal != "" {
			lines = append(lines, line{styled(m.prompt.refusal, red)})
		}
		lines = append(lines, keyRow(action{key: "enter", label: "start"}, action{key: "esc", label: "cancel"}))
	}

	if m.mode == modePicker {
		row := line{styled("Flags:")}
		for _, f := range flags.All {
			row = append(row, styled("  "), styled("["+string(f.Letter())+"]", bold, cyan), styled(" "+f.Description(), dim), toggle(m.draft.Has(f)))
		}
		lines = append(lines, nil, row, nil,
			keyRow(action{key: "enter", label: "apply"}, action{key: "r", label: "reset"}, action{key: "esc", label: "cancel"}))
	} else {
		screen := m.flags.Has(flags.Display)
		lines = append(lines, nil, keyRow(
			action{key: "o", label: "on"},
			action{key: "x", label: "off", dim: m.session == nil},
			action{key: "t", label: "timed"},
			action{key: "w", label: "while"},
			action{key: "s", label: "screen", toggled: &screen},
			action{key: "f", label: "advanced"},
			action{key: "q", label: "quit"},
		))
	}

	for i, l := range lines {
		if len(l) > 0 {
			lines[i] = append(line{styled(" ")}, l...)
		}
	}
	return lines
}

func statusLines(o *observed) []line {
	if o == nil {
		return []line{{styled("○ Inactive — no caffeinate running", dim)}}
	}
	info := o.session
	lines := []line{{styled("● Active — preventing sleep", green)}}
	switch info.Owner.Kind {
	case caffeinate.OwnerApp:
		lines = append(lines, line{
			styled("  Started by "+info.Owner.Name+" ", yellow),
			styled(fmt.Sprintf("(PID %d)", info.Owner.PID), yellow, dim),
		})
	case caffeinate.OwnerUnknown:
		lines = append(lines, line{styled("  Started by another app", yellow)})
	}
	lines = append(lines,
		line{styled("  " + flags.Describe(info.Flags))},
		line{styled("  Running for " + caffeinate.FormatDuration(info.Elapsed(o.at)))})
	if info.Watching != nil {
		lines = append(lines, line{
			styled("  Until " + info.Watching.Name + " exits "),
			styled(fmt.Sprintf("(PID %d)", info.Watching.PID), dim),
		})
	}
	if left, ok := info.Remaining(o.at); ok {
		var styles []sgr
		switch {
		case left < time.Minute:
			styles = []sgr{red}
		case left*10 < info.Timeout:
			styles = []sgr{yellow}
		}
		lines = append(lines, line{styled("  Remaining: "), styled(caffeinate.FormatDuration(left), styles...)})
	} else if info.Watching == nil {
		lines = append(lines, line{styled("  Duration: indefinite", dim)})
	}
	return lines
}
