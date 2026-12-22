package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func candidate(t *testing.T) string {
	t.Helper()
	bin := os.Getenv("LATTE_E2E_BIN")
	if bin == "" {
		t.Skip("set LATTE_E2E_BIN to an absolute latte binary path")
	}
	if !filepath.IsAbs(bin) {
		t.Fatal("LATTE_E2E_BIN must be an absolute path")
	}
	info, err := os.Stat(bin)
	check(t, err)
	if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		t.Fatalf("LATTE_E2E_BIN is not executable: %s", bin)
	}
	return bin
}

func waitFor(t *testing.T, condition func() bool, description string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}

type recording struct {
	Env   []string       `json:"env"`
	Stdin string         `json:"stdin"`
	Steps []recordedStep `json:"steps"`
}

type recordedStep struct {
	Argv       *[]string `json:"argv,omitempty"`
	Action     string    `json:"action,omitempty"`
	Stdout     []string  `json:"stdout,omitempty"`
	Stderr     []string  `json:"stderr,omitempty"`
	Screen     []string  `json:"screen,omitempty"`
	Styles     []string  `json:"styles,omitempty"`
	Exit       *int      `json:"exit,omitempty"`
	Caffeinate []string  `json:"caffeinate"`
}

var (
	dynamicTime = regexp.MustCompile(`(Running for:? |Remaining: |Caffeinate is already running \()(?:-?\d+(?:h|m|s)(?: \d+(?:h|m|s))*)`)
	pidContext  = regexp.MustCompile(`(?m)(?:PID |(?:^| )-w |--while(?:=| )|^  )([0-9]+)\b`)
)

var candidateVersion = sync.OnceValue(func() string {
	out, err := exec.Command(os.Getenv("LATTE_E2E_BIN"), "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
})

func (s *sandbox) normalize(text string, pids []int) string {
	if v := candidateVersion(); v != "" {
		text = strings.ReplaceAll(text, v, "<version>")
	}
	text = strings.ReplaceAll(text, s.bin+"/", "<fixture-bin>/")
	text = dynamicTime.ReplaceAllString(text, "${1}<dur>")
	text = pidContext.ReplaceAllStringFunc(text, func(token string) string {
		m := pidContext.FindStringSubmatchIndex(token)
		n, _ := strconv.Atoi(token[m[2]:m[3]])
		if slices.Contains(pids, n) {
			return token[:m[2]] + "<pid>"
		}
		return token
	})
	rows := strings.Split(text, "\n")
	for i := range rows {
		rows[i] = strings.TrimRight(rows[i], " \t\r")
	}
	return strings.Join(rows, "\n")
}

func lines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func (s *sandbox) observe(step recordedStep, args []string, stdout, stderr, screen string, exit *int) recordedStep {
	pids := slices.Clone(s.pids)
	sessions := s.sessions()
	step.Caffeinate = make([]string, 0, len(sessions))
	for _, p := range sessions {
		pids = append(pids, p.pid)
	}
	for _, p := range sessions {
		step.Caffeinate = append(step.Caffeinate, s.normalize(p.args, pids))
	}
	if args != nil {
		argv := make([]string, 0, len(args))
		for i, arg := range args {
			if i > 0 && args[i-1] == "--while" {
				if n, err := strconv.Atoi(arg); err == nil && slices.Contains(pids, n) {
					arg = "<pid>"
				}
			}
			argv = append(argv, s.normalize(arg, pids))
		}
		step.Argv = &argv
	}
	step.Stdout = lines(s.normalize(stdout, pids))
	step.Stderr = lines(s.normalize(stderr, pids))
	step.Screen = lines(s.normalize(screen, pids))
	step.Exit = exit
	return step
}

func (s *sandbox) cli(bin string, args []string, ancestor bool) recordedStep {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := s.command(ctx, bin, args...)
	if ancestor {
		return s.enclosingCLI(cmd, args)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if ctx.Err() != nil {
		s.t.Fatalf("command %q timed out: %v", args, ctx.Err())
	}
	code := exitCode(err)
	return s.observe(recordedStep{}, args, out.String(), errOut.String(), "", &code)
}

func (s *sandbox) enclosingCLI(candidate *exec.Cmd, args []string) recordedStep {
	s.t.Helper()
	cmd := s.fixture(targetName, candidate.Args...)
	var out, errOut capture
	cmd.Stdout, cmd.Stderr = &out, &errOut
	pid, _ := s.start(cmd)
	s.pids = append(s.pids, pid)
	path := filepath.Join(s.dir, "ancestor-exit")
	waitFor(s.t, func() bool {
		info, err := os.Stat(path)
		return err == nil && info.Size() > 0
	}, "enclosing app's candidate to exit")
	result, err := os.ReadFile(path)
	check(s.t, err)
	code, err := strconv.Atoi(string(result))
	check(s.t, err)
	ps := s.sessions()
	if code == 0 && (len(ps) != 1 || !strings.HasSuffix(ps[0].args, " -w "+strconv.Itoa(pid))) {
		s.t.Errorf("watch should select enclosing app PID %d from two matches: %+v", pid, ps)
	}
	return s.observe(recordedStep{}, args, out.String(), errOut.String(), "", &code)
}

func jsonRecording(t *testing.T, r recording) []byte {
	t.Helper()
	if r.Env == nil {
		r.Env = []string{}
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	check(t, encoder.Encode(r))
	return buf.Bytes()
}

type allowance uint8

const (
	exact                 allowance = 0
	helpText              allowance = 1
	removedFrameworkFlags allowance = 2
	versionNewline        allowance = 4
	frameworkErrorNewline allowance = 5
	completionText        allowance = 6
)

func allowOneBlankLine(stream []string) []string {
	if len(stream) >= 2 && stream[len(stream)-1] == "" && stream[len(stream)-2] == "" {
		return stream[:len(stream)-1]
	}
	return stream
}

func tokenAppears(name, output, token string) bool {
	if strings.Contains(output, token) {
		return true
	}
	if name != "cli/completions-fish" || !strings.HasPrefix(token, "--") {
		return false
	}
	flag := regexp.QuoteMeta(strings.TrimPrefix(token, "--"))
	pattern := regexp.MustCompile(`(?m)^[^\n]*\bcomplete +[^\n]* (?:-l|--long-option) +['"]?` + flag + `\b`)
	return pattern.MatchString(output)
}

func compare(t *testing.T, name string, got recording, allowed allowance, tokens []string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name+".json")
	if allowed == helpText || allowed == completionText {
		step := got.Steps[0]
		output := strings.Join(step.Stdout, "\n")
		if *step.Exit != 0 {
			t.Errorf("expected exit 0, got %d\n%s\n%s", *step.Exit, output, strings.Join(step.Stderr, "\n"))
		}
		if len(step.Stderr) != 0 {
			t.Errorf("unexpected stderr: %q", step.Stderr)
		}
		for _, token := range tokens {
			if tokenAppears(name, output, token) {
				continue
			}
			t.Errorf("expected %q in command output:\n%s", token, output)
		}
	}
	if os.Getenv("LATTE_E2E_UPDATE") == "1" {
		check(t, os.MkdirAll(filepath.Dir(path), 0755))
		check(t, os.WriteFile(path, jsonRecording(t, got), 0644))
		return
	}
	data, err := os.ReadFile(path)
	check(t, err)
	var want recording
	check(t, json.Unmarshal(data, &want))
	for _, r := range []*recording{&got, &want} {
		for i := range r.Steps {
			step := &r.Steps[i]
			// Entry 15. Every CLI case runs with stdout on a pipe.
			if strings.HasPrefix(name, "cli/") {
				step.Stdout = lines(sgr.ReplaceAllString(strings.Join(step.Stdout, "\n"), ""))
			}
			switch allowed {
			case helpText, completionText:
				step.Stdout, step.Stderr = nil, nil
			case removedFrameworkFlags:
				step.Stdout, step.Stderr, step.Exit = nil, nil, nil
			case versionNewline:
				step.Stdout = allowOneBlankLine(step.Stdout)
			case frameworkErrorNewline:
				step.Stdout, step.Stderr = allowOneBlankLine(step.Stdout), allowOneBlankLine(step.Stderr)
			}
		}
	}
	expected, actual := jsonRecording(t, want), jsonRecording(t, got)
	if bytes.Equal(expected, actual) {
		return
	}
	before, after := filepath.Join(t.TempDir(), "golden"), filepath.Join(t.TempDir(), "actual")
	check(t, os.WriteFile(before, expected, 0600))
	check(t, os.WriteFile(after, actual, 0600))
	diff, err := exec.Command("/usr/bin/diff", "-u", "-L", "golden", "-L", "actual", before, after).CombinedOutput()
	if exitCode(err) != 1 {
		t.Fatalf("diff failed: %v\n%s\nwant:\n%s\ngot:\n%s", err, diff, expected, actual)
	}
	t.Errorf("%s\n%s", path, diff)
}

func TestParity(t *testing.T) {
	bin := candidate(t)
	shims := fixtureBin(t)
	t.Run("CLI", func(t *testing.T) { testCLI(t, bin, shims) })
	t.Run("TTY", func(t *testing.T) { testTTY(t, bin, shims) })
	t.Run("TUI", func(t *testing.T) { testTUI(t, bin, shims) })
}
