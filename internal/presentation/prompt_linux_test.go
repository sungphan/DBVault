package presentation

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/sungphan/DBVault/internal/onboarding"
	"golang.org/x/sys/unix"
)

// Bubble Tea draws only on a real terminal, so this drives a menu through a
// pseudo-terminal. Linux only: that covers CI without a new dependency.
func TestSelectDrawsOnTerminal(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	fd := int(master.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		t.Fatal(err)
	}
	tty, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	drawn := make(chan bool, 1)
	go func() {
		var screen bytes.Buffer
		buf := make([]byte, 4096)
		for {
			n, err := master.Read(buf)
			if err != nil {
				return
			}
			screen.Write(buf[:n])
			if bytes.Contains(screen.Bytes(), []byte("Pick a backup")) && bytes.Contains(screen.Bytes(), []byte("second-backup")) {
				select {
				case drawn <- true:
					master.WriteString("j\r")
				default:
				}
			}
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p := &TerminalPrompter{In: tty, Out: &LockedWriter{Writer: tty, Mutex: new(sync.Mutex)}}
	got, err := p.Select(ctx, "Pick a backup", []onboarding.Choice{{Label: "first-backup", Value: "1"}, {Label: "second-backup", Value: "2"}}, "1")
	if err != nil || got != "2" {
		t.Fatalf("drawn=%t value=%q error=%v", len(drawn) == 1, got, err)
	}
}
