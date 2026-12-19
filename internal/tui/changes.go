package tui

import (
	"time"

	"github.com/Junnyyy/latte/internal/caffeinate"
	"github.com/Junnyyy/latte/internal/flags"
)

type changeKind uint8

const (
	changeOn    changeKind = iota // stay awake until stopped
	changeTimed                   // stay awake for timeout
	changeWhile                   // stay awake until target exits
	changeOff                     // stop the session
	changeApply                   // restart latte's session with the current flags
)

// change is something the user asked the session to become.
type change struct {
	kind    changeKind
	timeout time.Duration     // changeTimed
	target  caffeinate.Target // changeWhile
}

type planKind uint8

const (
	planNothing planKind = iota
	planStart
	planStop
)

// plan is what a change does to the session as it is when the change runs.
type plan struct {
	kind planKind
	spec caffeinate.Spec // planStart
}

// planChange decides what c does to session, given the dashboard's flags, at now.
func planChange(c change, session *caffeinate.Session, set flags.Set, now time.Time) plan {
	var ours *caffeinate.Session
	if session != nil && session.Owner.Kind == caffeinate.OwnerLatte {
		ours = session
	}
	start := func(timeout time.Duration, watch *caffeinate.Target) plan {
		return plan{kind: planStart, spec: caffeinate.Spec{Flags: set, Timeout: timeout, Watch: watch}}
	}

	switch c.kind {
	case changeOn:
		if ours != nil && ours.Timeout == 0 && ours.Watching == nil && runsWith(ours, set) {
			return plan{}
		}
		return start(0, nil)
	case changeTimed:
		return start(c.timeout, nil)
	case changeWhile:
		target := c.target
		return start(0, &target)
	case changeOff:
		if session != nil {
			return plan{kind: planStop}
		}
		return plan{}
	default: // changeApply
		if ours == nil || runsWith(ours, set) {
			return plan{}
		}
		left, timed := ours.Remaining(now)
		if timed && left == 0 {
			return plan{}
		}
		return start(left, ours.Watching)
	}
}

func runsWith(s *caffeinate.Session, set flags.Set) bool {
	running, ok := flags.Parse(s.Flags)
	return ok && running == set
}
