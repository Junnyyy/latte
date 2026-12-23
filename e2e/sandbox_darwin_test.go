package e2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	marker       = "latte/caffeinate"
	targetName   = "lattetestapp"
	ownerName    = "lattetestowner"
	scopeKey     = "LATTE_E2E_SCOPE"
	latteProfile = `(version 1)(allow default)(deny process-exec (literal "/usr/bin/caffeinate") (literal "/usr/bin/pkill"))`
)

func TestMain(m *testing.M) {
	if scope := os.Getenv(scopeKey); scope != "" {
		err := runFixture(scope, filepath.Base(os.Args[0]), os.Args[1:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type sandbox struct {
	t    *testing.T
	dir  string
	bin  string
	env  []string
	pids []int
}

func fixtureBin(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	self, err := os.Executable()
	check(t, err)
	program, err := os.ReadFile(self)
	check(t, err)
	for _, name := range []string{"caffeinate", "pgrep", "pkill", targetName, ownerName} {
		check(t, os.WriteFile(filepath.Join(bin, name), program, 0700))
	}
	// macOS ships ps setuid and sandbox-exec refuses to launch it that way.
	// Copy it with ordinary permissions and sign it without system entitlements.
	// It still reads the real process table for processes owned by our user.
	installPS(t, filepath.Join(bin, "ps"))
	return bin
}

// macOS 15 kills an arm64e binary that Apple didn't sign, which the copy of
// ps becomes once re-signed. There the Intel slice runs under Rosetta instead.
func installPS(t *testing.T, psPath string) {
	t.Helper()
	copies := [][]string{
		{"/bin/cp", "/bin/ps", psPath},
		{"/usr/bin/lipo", "/bin/ps", "-thin", "x86_64", "-output", psPath},
	}
	var failures []string
	for _, copy := range copies {
		err := tryPS(copy, psPath)
		if err == nil {
			return
		}
		failures = append(failures, fmt.Sprintf("%s: %v", copy[0], err))
	}
	t.Fatalf("no copy of ps runs here: %s", strings.Join(failures, "; "))
}

func tryPS(copy []string, psPath string) error {
	_ = os.Remove(psPath)
	steps := [][]string{copy, {"/bin/chmod", "0700", psPath}, {"/usr/bin/codesign", "--force", "--sign", "-", psPath},
		{psPath, "-o", "pid=", "-p", strconv.Itoa(os.Getpid())}}
	for _, step := range steps {
		if out, err := exec.Command(step[0], step[1:]...).CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %v: %q", filepath.Base(step[0]), err, out)
		}
	}
	return nil
}

func newSandbox(t *testing.T, bin string, delta []string) *sandbox {
	t.Helper()
	s := &sandbox{t: t, dir: t.TempDir(), bin: bin}
	s.env = append([]string{
		"PATH=" + bin + ":/usr/bin:/bin",
		"HOME=" + s.dir,
		"TERM=xterm-256color",
		"LANG=en_US.UTF-8",
		scopeKey + "=" + s.dir,
	}, delta...)
	check(t, os.WriteFile(filepath.Join(s.dir, "pids"), nil, 0600))
	t.Cleanup(func() {
		if _, err := stopSessions(s.dir); err != nil {
			t.Errorf("sandbox cleanup: %v", err)
		}
	})
	return s
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (s *sandbox) command(ctx context.Context, bin string, args ...string) *exec.Cmd {
	wrapped := append([]string{"-p", latteProfile, bin}, args...)
	cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", wrapped...)
	cmd.Env = s.env
	return cmd
}

func (s *sandbox) fixture(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(filepath.Join(s.bin, name), args...)
	cmd.Env = s.env
	return cmd
}

func (s *sandbox) start(cmd *exec.Cmd) (int, func()) {
	s.t.Helper()
	check(s.t, cmd.Start())
	pid := cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	stop := func() {
		_ = cmd.Process.Kill()
		<-done
	}
	stop = sync.OnceFunc(stop)
	s.t.Cleanup(stop)
	return pid, stop
}

func (s *sandbox) target() (int, func()) {
	s.t.Helper()
	pid, stop := s.start(s.fixture(targetName))
	s.pids = append(s.pids, pid)
	return pid, stop
}

func (s *sandbox) seed(argv0 string, args ...string) int {
	s.t.Helper()
	cmd := s.fixture("caffeinate", args...)
	cmd.Args[0] = argv0
	pid, _ := s.start(cmd)
	s.waitSession(func(p process) bool { return p.pid == pid })
	return pid
}

func (s *sandbox) foreign(orphan bool) int {
	s.t.Helper()
	mode := "parent"
	if orphan {
		mode = "orphan"
	}
	cmd := s.fixture(ownerName, mode)
	if orphan {
		output, err := cmd.CombinedOutput()
		if err != nil {
			s.t.Fatalf("orphan fixture: %v: %s", err, output)
		}
	} else {
		pid, _ := s.start(cmd)
		s.pids = append(s.pids, pid)
	}
	p := s.waitSession(func(p process) bool {
		return p.args == "caffeinate -i" && (p.ppid == 1) == orphan
	})
	return p.pid
}

func (s *sandbox) waitSession(match func(process) bool) process {
	s.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, p := range s.sessions() {
			if match(p) {
				return p
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	s.t.Fatalf("fixture process did not appear: %+v", s.sessions())
	return process{}
}

func (s *sandbox) sessions() []process {
	s.t.Helper()
	p, err := sandboxSessions(s.dir)
	check(s.t, err)
	return p
}

func runFixture(scope, name string, args []string) error {
	switch name {
	case "caffeinate":
		if os.Getenv("LATTE_E2E_FAIL_START") == "1" {
			return fmt.Errorf("injected caffeinate start failure")
		}
		if os.Getenv("LATTE_E2E_SLOW_START") == "1" {
			time.Sleep(500 * time.Millisecond)
		}
		return fakeCaffeinate(scope, args)
	case "pgrep", "pkill":
		if !slices.Equal(args, []string{"-x", "caffeinate"}) {
			return fmt.Errorf("%s refuses %q", name, args)
		}
		if name == "pkill" {
			count, err := stopSessions(scope)
			if err == nil && count == 0 {
				os.Exit(1)
			}
			return err
		}
		if err := awaitStarting(scope, os.Getppid()); err != nil {
			return err
		}
		ps, err := sandboxSessions(scope)
		if err == nil && len(ps) == 0 {
			os.Exit(1)
		}
		for _, p := range ps {
			fmt.Println(p.pid)
		}
		return err
	case targetName:
		if len(args) != 0 {
			cmd := exec.Command(args[0], args[1:]...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			code := exitCode(cmd.Run())
			if err := os.WriteFile(filepath.Join(scope, "ancestor-exit"), []byte(strconv.Itoa(code)), 0600); err != nil {
				return err
			}
			time.Sleep(fixtureLifetime)
			return nil
		}
		time.Sleep(fixtureLifetime)
		return nil
	case ownerName:
		if len(args) != 1 || (args[0] != "parent" && args[0] != "orphan") {
			return fmt.Errorf("invalid owner fixture arguments: %q", args)
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		child := exec.Command(filepath.Join(filepath.Dir(exe), "caffeinate"), "-i")
		child.Args[0] = "caffeinate"
		child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if args[0] == "parent" {
			return child.Run()
		}
		return child.Start()
	default:
		return fmt.Errorf("unexpected fixture executable %q", name)
	}
}

const fixtureLifetime = 2 * time.Minute

func fakeCaffeinate(scope string, args []string) error {
	deadline := time.Now().Add(fixtureLifetime)
	watchPID := 0
	for i := 0; i < len(args)-1; i++ {
		switch args[i] {
		case "-t":
			seconds, err := strconv.Atoi(args[i+1])
			if err == nil {
				deadline = time.Now().Add(time.Duration(seconds) * time.Second)
			}
			i++
		case "-w":
			watchPID, _ = strconv.Atoi(args[i+1])
			if watchPID <= 0 {
				return nil
			}
			i++
		}
	}
	alive := func() bool {
		return (watchPID == 0 || syscall.Kill(watchPID, 0) != syscall.ESRCH) && time.Now().Before(deadline)
	}
	if !alive() {
		return nil
	}
	pid := os.Getpid()
	p, err := readProcess(pid)
	if err != nil {
		return err
	}
	file := filepath.Join(scope, "pids")
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%d %s\n", pid, p.identity)
	f.Close()
	if err != nil {
		return err
	}
	for alive() {
		if _, err := os.Stat(file); err != nil {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return nil
}

type process struct {
	pid, ppid      int
	args, identity string
}

func readProcess(pid int) (process, error) {
	exe := "/bin/ps"
	if os.Getenv(scopeKey) != "" {
		bin, _, _ := strings.Cut(os.Getenv("PATH"), ":")
		exe = filepath.Join(bin, "ps")
	}
	cmd := exec.Command(exe, "-ww", "-o", "ppid=,state=,lstart=,args=", "-p", strconv.Itoa(pid))
	cmd.Env = []string{"LC_ALL=C"}
	out, err := cmd.Output()
	if err != nil {
		return process{}, err
	}
	line := strings.TrimSpace(string(out))
	fields := strings.Fields(line)
	if len(fields) < 8 {
		return process{}, fmt.Errorf("unexpected ps row for %d: %q", pid, line)
	}
	if strings.HasPrefix(fields[1], "Z") {
		return process{}, os.ErrProcessDone
	}
	ppid, err := strconv.Atoi(fields[0])
	if err != nil {
		return process{}, err
	}
	identity := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(line, fields[0])), fields[1]))
	return process{pid, ppid, strings.Join(fields[7:], " "), identity}, nil
}

// awaitStarting waits until each live fake caffeinate that latte spawned has
// registered. A fake runs ps first, which can outlast latte's 100 ms window.
func awaitStarting(scope string, lattePID int) error {
	starting := func() (bool, error) {
		pids, err := realPgrep("-P", strconv.Itoa(lattePID), "-x", "caffeinate")
		if err != nil {
			return false, err
		}
		registered, err := registrations(scope)
		if err != nil {
			return false, err
		}
		for _, raw := range pids {
			if _, ok := registered[raw]; ok {
				continue
			}
			pid, err := strconv.Atoi(raw)
			if err != nil {
				return false, err
			}
			if _, err := readProcess(pid); err == nil {
				return true, nil
			}
		}
		return false, nil
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if waiting, err := starting(); err != nil || !waiting {
			return err
		}
		time.Sleep(15 * time.Millisecond)
	}
	return fmt.Errorf("a fake caffeinate did not register")
}

func realPgrep(args ...string) ([]string, error) {
	out, err := exec.Command("/usr/bin/pgrep", args...).Output()
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("real pgrep: %w", err)
	}
	return strings.Fields(string(out)), nil
}

func registrations(scope string) (map[string]string, error) {
	data, err := os.ReadFile(filepath.Join(scope, "pids"))
	if err != nil {
		return nil, err
	}
	registered := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		pid, identity, ok := strings.Cut(line, " ")
		if ok {
			registered[pid] = identity
		}
	}
	return registered, nil
}

func sandboxSessions(scope string) ([]process, error) {
	registered, err := registrations(scope)
	if err != nil {
		return nil, err
	}
	pids, err := realPgrep("-x", "caffeinate")
	if err != nil {
		return nil, err
	}
	var sessions []process
	for _, raw := range pids {
		identity, ok := registered[raw]
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(raw)
		if err != nil || pid <= 1 {
			continue
		}
		p, err := readProcess(pid)
		if err == nil && p.identity == identity {
			sessions = append(sessions, p)
		}
	}
	return sessions, nil
}

func stopSessions(scope string) (int, error) {
	sessions, err := sandboxSessions(scope)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, p := range sessions {
		current, err := readProcess(p.pid)
		if err != nil || current.identity != p.identity {
			continue
		}
		switch err := syscall.Kill(p.pid, syscall.SIGTERM); err {
		case nil:
			count++
		case syscall.ESRCH:
		default:
			return count, err
		}
	}
	return count, nil
}

func TestSandboxFixtures(t *testing.T) {
	_ = candidate(t)
	s := newSandbox(t, fixtureBin(t), nil)
	pid, stop := s.target()
	s.foreign(true)
	s.foreign(false)
	s.seed(marker, "-is", "-w", strconv.Itoa(pid), "-t", "20")
	if got := len(s.sessions()); got != 3 {
		t.Fatalf("found %d fake sessions, want 3", got)
	}
	stop()
	waitFor(t, func() bool { return len(s.sessions()) == 2 }, "fake watch target exit")
	s.seed(marker, "-is", "-t", "1")
	waitFor(t, func() bool { return len(s.sessions()) == 2 }, "fake timeout")
	if err := s.fixture("pkill", "-x", "caffeinate").Run(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(s.sessions()) == 0 }, "fake stop")
	if err := s.fixture("pkill", "-x", "caffeinate").Run(); exitCode(err) != 1 {
		t.Fatalf("empty fake pkill: %v", err)
	}
	if err := s.fixture("pkill", "-f", "caffeinate").Run(); exitCode(err) != 2 {
		t.Fatalf("unsafe args should be refused, got %v", err)
	}
}

func TestSlowFakeStart(t *testing.T) {
	bin := candidate(t)
	s := newSandbox(t, fixtureBin(t), []string{"LATTE_E2E_SLOW_START=1"})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if out, err := s.command(ctx, bin, "on").CombinedOutput(); err != nil {
		t.Fatalf("latte on: %v: %s", err, out)
	}
	if got := len(s.sessions()); got != 1 {
		t.Fatalf("found %d fake sessions, want 1", got)
	}
}
