package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
	"unsafe"
)

const columns, rows = 100, 40

func ioctl(tty *os.File, request, arg uintptr) error {
	_, _, err := syscall.Syscall(syscall.SYS_IOCTL, tty.Fd(), request, arg)
	if err != 0 {
		return err
	}
	return nil
}

func openPTY(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	check(t, err)
	t.Cleanup(func() { master.Close() })
	check(t, ioctl(master, syscall.TIOCPTYGRANT, 0))
	check(t, ioctl(master, syscall.TIOCPTYUNLK, 0))
	var name [128]byte
	check(t, ioctl(master, syscall.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))))
	slave, err := os.OpenFile(string(bytes.TrimRight(name[:], "\x00")), os.O_RDWR|syscall.O_NOCTTY, 0)
	check(t, err)
	t.Cleanup(func() { slave.Close() })
	size := [4]uint16{rows, columns, 0, 0}
	check(t, ioctl(slave, syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&size[0]))))
	return master, slave
}

type capture struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *capture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Write(p)
}

func (c *capture) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

type terminal struct {
	t                   *testing.T
	master              *os.File
	stdout, stderr, tty capture
	done                chan error
	drained             chan struct{}
	ctx                 context.Context
	outTTY, errTTY      bool
}

func (s *sandbox) terminal(bin string, args []string, outTTY, errTTY bool) *terminal {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	s.t.Cleanup(cancel)
	master, slave := openPTY(s.t)
	p := &terminal{t: s.t, ctx: ctx, master: master, done: make(chan error, 1),
		drained: make(chan struct{}), outTTY: outTTY, errTTY: errTTY}

	// Give latte its own foreground process group, as in a terminal tab.
	// Ink's caffeinate would get a hangup if latte were the session leader.
	cmd := s.command(ctx, bin, args...)
	if errTTY {
		wrapped := append([]string{"-c", `set -m; "$@"`, "e2e"}, cmd.Args...)
		cmd = exec.CommandContext(ctx, "/bin/bash", wrapped...)
	}
	cmd.Env = s.env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, &p.stdout, &p.stderr
	if outTTY {
		cmd.Stdout = slave
	}
	if errTTY {
		cmd.Stderr = slave
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	check(s.t, cmd.Start())
	go func() {
		defer close(p.drained)
		_, _ = io.Copy(&p.tty, master) // Darwin returns EIO after the slave closes.
	}()
	go func() { p.done <- cmd.Wait(); close(p.done) }()
	s.t.Cleanup(func() {
		cancel()
		_ = master.Close()
		<-p.done
		<-p.drained
	})
	check(s.t, slave.Close())
	return p
}

func (p *terminal) waitText(current func() string, all ...string) {
	p.t.Helper()
	var visible string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		visible = current()
		found := true
		for _, want := range all {
			found = found && strings.Contains(visible, want)
		}
		if found {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	p.t.Fatalf("waiting for %q\nvisible:\n%s\nterminal bytes: %q", all, visible, p.tty.String())
}

func (p *terminal) typeKeys(keys string) {
	p.t.Helper()
	if len(keys) > 1 && keys[0] == 0x1b {
		// A terminal writes an escape sequence, such as an arrow key, at once.
		_, err := io.WriteString(p.master, keys)
		check(p.t, err)
		time.Sleep(45 * time.Millisecond)
		return
	}
	for _, key := range keys {
		_, err := io.WriteString(p.master, string(key))
		check(p.t, err)
		// Ink's prompt accepts single characters and drops pasted strings.
		time.Sleep(45 * time.Millisecond)
	}
}

func (p *terminal) finish() int {
	p.t.Helper()
	var err error
	select {
	case err = <-p.done:
	case <-time.After(3 * time.Second):
		p.t.Fatalf("terminal did not exit: stdout=%q stderr=%q tty=%q", p.stdout.String(), p.stderr.String(), p.tty.String())
	}
	if p.ctx.Err() != nil {
		p.t.Fatalf("terminal command timed out: %q", p.tty.String())
	}
	select {
	case <-p.drained:
	case <-time.After(time.Second):
		p.t.Fatal("PTY still open after command exit")
	}
	return exitCode(err)
}

func (p *terminal) output() (string, string) {
	out, errOut := p.stdout.String(), p.stderr.String()
	if p.outTTY {
		out = p.tty.String()
	}
	if p.errTTY {
		errOut = p.tty.String()
	}
	return strings.ReplaceAll(out, "\r\n", "\n"), strings.ReplaceAll(errOut, "\r\n", "\n")
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal())
		}
		return exit.ExitCode()
	}
	panic(fmt.Sprintf("could not launch process: %v", err))
}

type display struct {
	grid     [rows][columns]rune
	row, col int
}

func (d *display) lineFeed() {
	if d.row == rows-1 {
		copy(d.grid[:], d.grid[1:])
		clear(d.grid[rows-1][:])
	} else {
		d.row++
	}
}

func (d *display) control(params string, command byte) {
	if strings.HasPrefix(params, "?") {
		return
	}
	parts := strings.Split(params, ";")
	n, _ := strconv.Atoi(parts[0])
	step := max(n, 1)
	switch command {
	case 'A':
		d.row = max(0, d.row-step)
	case 'B':
		d.row = min(rows-1, d.row+step)
	case 'C':
		d.col = min(columns-1, d.col+step)
	case 'D':
		d.col = max(0, d.col-step)
	case 'E':
		d.row, d.col = min(rows-1, d.row+step), 0
	case 'F':
		d.row, d.col = max(0, d.row-step), 0
	case 'G':
		d.col = min(columns-1, step-1)
	case 'H', 'f':
		d.row, d.col = min(rows-1, step-1), 0
		if len(parts) > 1 {
			col, _ := strconv.Atoi(parts[1])
			d.col = min(columns-1, max(col-1, 0))
		}
	case 'J':
		switch n {
		case 0:
			clear(d.grid[d.row][d.col:])
			clear(d.grid[d.row+1:])
		case 1:
			clear(d.grid[:d.row])
			clear(d.grid[d.row][:min(columns, d.col+1)])
		case 2, 3:
			clear(d.grid[:])
		}
	case 'K':
		switch n {
		case 0:
			clear(d.grid[d.row][d.col:])
		case 1:
			clear(d.grid[d.row][:min(columns, d.col+1)])
		case 2:
			clear(d.grid[d.row][:])
		}
	}
}

func visibleScreen(raw string) string {
	var d display
	for len(raw) > 0 {
		if strings.HasPrefix(raw, "\x1b[") {
			end := 2
			for end < len(raw) && (raw[end] < '@' || raw[end] > '~') {
				end++
			}
			if end == len(raw) {
				break
			}
			d.control(raw[2:end], raw[end])
			raw = raw[end+1:]
			continue
		}
		if !utf8.FullRuneInString(raw) {
			break
		}
		r, width := utf8.DecodeRuneInString(raw)
		raw = raw[width:]
		switch r {
		case '\r':
			d.col = 0
		case '\n':
			d.lineFeed()
		case '\b':
			d.col = max(0, d.col-1)
		default:
			if r >= ' ' && r != 0x7f {
				if d.col == columns {
					d.lineFeed()
					d.col = 0
				}
				d.grid[d.row][d.col] = r
				d.col++
				if r == '☕' && d.col < columns {
					d.grid[d.row][d.col] = -1
					d.col++
				}
			}
		}
	}
	lines := make([]string, rows)
	for row, cells := range d.grid {
		var line strings.Builder
		for _, cell := range cells {
			switch cell {
			case 0:
				line.WriteByte(' ')
			case -1:
			default:
				line.WriteRune(cell)
			}
		}
		lines[row] = strings.TrimRight(line.String(), " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func (p *terminal) screen() string { return visibleScreen(p.tty.String()) }

func TestVisibleScreen(t *testing.T) {
	raw := "\x1b[?2026h\x1b[?25l☕ latte\r\n\r\nold\r\n\x1b[1A\x1b[2K新 row\b!\x1b[?2026l"
	if got, want := visibleScreen(raw), "☕ latte\n\n新 ro!"; got != want {
		t.Fatalf("screen %q, want %q", got, want)
	}
}
