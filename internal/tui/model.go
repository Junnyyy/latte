package tui

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Junnyyy/latte/internal/caffeinate"
	"github.com/Junnyyy/latte/internal/flags"
)

type mode uint8

const (
	modeIdle mode = iota
	modeTimed
	modeWhile
	modePicker
)

type observed struct {
	session caffeinate.Session
	at      time.Time
}

type slot struct {
	id        int
	change    change
	resolving bool
}

type outcome uint8

const (
	outcomeApplied outcome = iota
	outcomeUnchanged
	outcomeFailed
	outcomeDropped
	outcomeCancelled
	outcomeRefused
)

type prompt struct {
	value   string
	refusal string
	pending int
}

type model struct {
	session  *observed
	flags    flags.Set
	defaults flags.Set
	err      string
	mode     mode
	prompt   prompt
	draft    flags.Set

	queue    []*slot
	inFlight *slot
	failure  string
	version  int
	nextID   int
	quit     bool

	now func() time.Time
}

type (
	tickMsg    struct{}
	startedMsg struct {
		session *caffeinate.Session
		err     error
	}
	stoppedMsg    struct{}
	inputEndedMsg struct{}
	detectedMsg   struct {
		version int
		session *caffeinate.Session
	}
	recoveredMsg struct{ session *caffeinate.Session }
	resolvedMsg  struct {
		slot   int
		target caffeinate.Target
		err    error
	}
)

type (
	restartEffect struct{ spec caffeinate.Spec }
	stopEffect    struct{}
	detectEffect  struct{ version int }
	recoverEffect struct{}
	resolveEffect struct {
		slot  int
		query string
	}
)

func newModel(initial *caffeinate.Session, defaults flags.Set, now func() time.Time) *model {
	m := &model{flags: defaults, defaults: defaults, now: now}
	if initial != nil {
		m.session = &observed{*initial, now()}
		if set, ok := flags.Parse(initial.Flags); ok && initial.Owner.Kind == caffeinate.OwnerLatte {
			m.flags = set
		}
	}
	return m
}

func (m *model) update(msg any) []any {
	var effects []any
	switch msg := msg.(type) {
	case key:
		effects = m.press(msg)
	case inputEndedMsg:
		m.quit = true
	case tickMsg:
		if m.inFlight == nil && m.session != nil {
			effects = append(effects, detectEffect{m.version})
		}
	case detectedMsg:
		if msg.version == m.version {
			m.writeSession(m.observe(msg.session))
		}
	case startedMsg:
		if msg.err != nil {
			m.failure = "Failed to start: " + msg.err.Error()
			return []any{recoverEffect{}}
		}
		m.writeSession(&observed{*msg.session, msg.session.Started})
		m.finish(outcomeApplied)
	case recoveredMsg:
		m.writeSession(m.observe(msg.session))
		m.err = m.failure
		m.finish(outcomeFailed)
	case stoppedMsg:
		m.writeSession(nil)
		m.finish(outcomeApplied)
	case resolvedMsg:
		if i := m.find(msg.slot); i >= 0 {
			if msg.err != nil {
				m.withdraw(i, outcomeRefused, msg.err.Error())
			} else {
				m.queue[i].change = change{kind: changeWhile, target: msg.target}
				m.queue[i].resolving = false
			}
		}
	}
	return append(effects, m.pump()...)
}

func (m *model) observe(s *caffeinate.Session) *observed {
	if s == nil {
		return nil
	}
	return &observed{*s, m.now()}
}

func (m *model) writeSession(o *observed) {
	m.version++
	m.session = o
}

func (m *model) enqueue(c change, resolving bool) int {
	m.nextID++
	m.queue = append(m.queue, &slot{id: m.nextID, change: c, resolving: resolving})
	return m.nextID
}

func (m *model) find(id int) int {
	return slices.IndexFunc(m.queue, func(s *slot) bool { return s.id == id })
}

func (m *model) withdraw(i int, o outcome, reason string) {
	s := m.queue[i]
	m.queue = slices.Delete(m.queue, i, i+1)
	m.settle(s.id, o, reason)
}

func (m *model) pump() []any {
	for m.inFlight == nil && len(m.queue) > 0 && !m.queue[0].resolving {
		head := m.queue[0]
		m.queue = m.queue[1:]
		m.version++
		var current *caffeinate.Session
		if m.session != nil {
			current = &m.session.session
		}
		p := planChange(head.change, current, m.flags, m.now())
		switch p.kind {
		case planNothing:
			m.settle(head.id, outcomeUnchanged, "")
		case planStart:
			m.inFlight = head
			return []any{restartEffect{p.spec}}
		case planStop:
			m.inFlight = head
			return []any{stopEffect{}}
		}
	}
	return nil
}

func (m *model) finish(o outcome) {
	done := m.inFlight
	m.inFlight = nil
	m.settle(done.id, o, "")
	if o == outcomeFailed {
		for _, waiting := range m.queue {
			m.settle(waiting.id, outcomeDropped, "")
		}
		m.queue = nil
	}
}

func (m *model) settle(id int, o outcome, reason string) {
	if id == 0 || id != m.prompt.pending {
		return
	}
	m.prompt.pending = 0
	if o == outcomeRefused {
		m.prompt.refusal = reason
	} else {
		m.close()
	}
}

func (m *model) close() {
	m.mode = modeIdle
	m.prompt = prompt{}
}

func (m *model) setFlags(set flags.Set) {
	m.flags = set
	m.enqueue(change{kind: changeApply}, false)
}

var (
	durationChar = regexp.MustCompile(`^[a-zA-Z0-9]$`)
	whileChar    = regexp.MustCompile(`^[\w .-]$`)
)

func (m *model) press(k key) []any {
	if k.kind == keyCtrlC {
		m.quit = true
		return nil
	}
	m.err = ""

	switch m.mode {
	case modeIdle:
		switch k.text() {
		case "o":
			m.enqueue(change{kind: changeOn}, false)
		case "x":
			m.enqueue(change{kind: changeOff}, false)
		case "t":
			m.mode = modeTimed
		case "w":
			m.mode = modeWhile
		case "s":
			m.setFlags(m.flags.Toggle(flags.Display))
		case "f":
			m.mode, m.draft = modePicker, m.flags
		case "q":
			m.quit = true
		}
	case modePicker:
		switch {
		case k.kind == keyEnter:
			m.setFlags(m.draft)
			m.close()
		case k.kind == keyEscape:
			m.close()
		case k.text() == "r":
			m.draft = m.defaults
		case k.kind == keyRune:
			if f, ok := flags.FromLetter(k.r); ok {
				m.draft = m.draft.Toggle(f)
			}
		}
	default:
		return m.typeInPrompt(k)
	}
	return nil
}

func (m *model) typeInPrompt(k key) []any {
	p := &m.prompt
	switch k.kind {
	case keyEscape:
		if i := m.find(p.pending); p.pending != 0 && i >= 0 {
			m.queue = slices.Delete(m.queue, i, i+1)
		}
		m.close()
	case keyEnter:
		query := strings.TrimSpace(p.value)
		if query == "" || p.pending != 0 {
			return nil
		}
		p.refusal = ""
		if m.mode == modeWhile {
			p.pending = m.enqueue(change{kind: changeWhile}, true)
			return []any{resolveEffect{p.pending, query}}
		}
		d, err := caffeinate.ParseDuration(query)
		if err != nil {
			p.refusal = `"` + query + `" is not a valid duration (use e.g. 30m, 2h, 90s)`
			return nil
		}
		p.pending = m.enqueue(change{kind: changeTimed, timeout: d}, false)
	case keyBackspace:
		if r := []rune(p.value); len(r) > 0 {
			p.value = string(r[:len(r)-1])
		}
		p.refusal = ""
	case keyRune:
		accepts := durationChar
		if m.mode == modeWhile {
			accepts = whileChar
		}
		if accepts.MatchString(k.text()) {
			p.value += k.text()
			p.refusal = ""
		}
	}
	return nil
}
