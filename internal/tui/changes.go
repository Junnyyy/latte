package tui

import (
	"time"

	"github.com/Junnyyy/latte/internal/caffeinate"
	"github.com/Junnyyy/latte/internal/flags"
)

type changeKind uint8

const (
	changeOn changeKind = iota
	changeTimed
	changeWhile
	changeOff
	changeApply
)

type change struct {
	kind    changeKind
	timeout time.Duration
	target  caffeinate.Target
}

type planKind uint8

const (
	planNothing planKind = iota
	planStart
	planStop
)

type plan struct {
	kind planKind
	spec caffeinate.Spec
}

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
	default:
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
