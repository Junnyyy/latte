package term

import (
	"bytes"
	"os"
	"syscall"
	"testing"
	"unsafe"
)

// openPTY returns the terminal side of a new pseudo-terminal.
func openPTY(t *testing.T) *os.File {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	t.Cleanup(func() { master.Close() })
	fd := master.Fd()
	var name [128]byte
	if err := ioctl(fd, syscall.TIOCPTYGRANT, nil); err != nil {
		t.Fatal(err)
	}
	if err := ioctl(fd, syscall.TIOCPTYUNLK, nil); err != nil {
		t.Fatal(err)
	}
	if err := ioctl(fd, syscall.TIOCPTYGNAME, unsafe.Pointer(&name)); err != nil {
		t.Fatal(err)
	}
	tty, err := os.OpenFile(string(name[:bytes.IndexByte(name[:], 0)]), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tty.Close() })
	return tty
}

func TestIsTerminal(t *testing.T) {
	tty := openPTY(t)
	if !IsTerminal(tty.Fd()) {
		t.Error("a pty is not a terminal")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if IsTerminal(r.Fd()) {
		t.Error("a pipe is a terminal")
	}
	if Width(r.Fd()) != 0 {
		t.Error("a pipe has a width")
	}
}

func TestMakeRawAndRestore(t *testing.T) {
	tty := openPTY(t)
	fd := tty.Fd()
	before, _ := getattr(fd)
	if before.Lflag&syscall.ECHO == 0 || before.Lflag&syscall.ICANON == 0 {
		t.Fatalf("a new pty is not in cooked mode: %#x", before.Lflag)
	}

	restore, err := MakeRaw(fd)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := getattr(fd)
	if raw.Lflag&(syscall.ECHO|syscall.ICANON|syscall.ISIG) != 0 || raw.Iflag&syscall.ICRNL != 0 {
		t.Errorf("raw mode kept echo, line, signal, or CR mapping: lflag %#x iflag %#x", raw.Lflag, raw.Iflag)
	}
	if raw.Oflag&syscall.ONLCR == 0 {
		t.Error("raw mode stopped mapping output newlines")
	}

	restore()
	after, _ := getattr(fd)
	if after != before {
		t.Error("restore left a different mode")
	}
}
