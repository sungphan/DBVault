package presentation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/sungphan/DBVault/internal/security"
)

func TestPromptPolicy(t *testing.T) {
	for _, tc := range []struct{ in, out, noninteractive, json, quiet, want bool }{
		{true, true, false, false, false, true}, {false, true, false, false, false, false},
		{true, false, false, false, false, false}, {true, true, true, false, false, false},
		{true, true, false, true, false, false}, {true, true, false, false, true, false},
	} {
		if got := PromptAllowed(tc.in, tc.out, tc.noninteractive, tc.json, tc.quiet); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	if CanPrompt(strings.NewReader(""), &bytes.Buffer{}, false, false, false) {
		t.Fatal("non-TTY permitted")
	}
}
func TestPromptColorsMessagesAndCancellation(t *testing.T) {
	for _, noColor := range []bool{false, true} {
		t.Run(fmt.Sprintf("noColor=%t", noColor), func(t *testing.T) {
			t.Setenv("NO_COLOR", "") // presence, even empty, disables color
			var out bytes.Buffer
			p := &TerminalPrompter{Out: &out, NoColor: noColor, Redactor: security.New("secret-value")}
			theme := p.themeStyles()
			if strings.Contains(theme.Focused.Title.Render("title")+theme.Focused.SelectSelector.Render(">"), "\x1b[") {
				t.Fatal("NO_COLOR ignored")
			}
			p.Message("host\x1b[2J secret-value postgres://u:p@host")
			if strings.Contains(out.String(), "secret-value") || strings.Contains(out.String(), "u:p@") || strings.Contains(out.String(), "\x1b") {
				t.Fatal("unsafe message", out.String())
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, err := p.Input(ctx, "Host", "")
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
}

// Bubble Tea draws nothing unless the output is a full terminal file, and the
// CLI always hands prompts a LockedWriter.
func TestPromptOutputExposesTerminalFile(t *testing.T) {
	wrapped := &LockedWriter{Writer: &LockedWriter{Writer: os.Stderr, Mutex: new(sync.Mutex)}, Mutex: new(sync.Mutex)}
	f, ok := promptOutput(wrapped).(interface {
		io.ReadWriteCloser
		Fd() uintptr
	})
	if !ok || f.Fd() != os.Stderr.Fd() {
		t.Fatal("prompt output hides the terminal from Bubble Tea")
	}
}

func TestCancellationReport(t *testing.T) {
	r := New(&bytes.Buffer{}, &bytes.Buffer{}, Options{})
	var bare, wrapped bytes.Buffer
	r.ErrorTo(&bare, "restore", "USAGE", "HELP", security.New("secret-value").Error(context.Canceled))
	r.ErrorTo(&wrapped, "restore", "USAGE", "HELP", fmt.Errorf("restore stage: %w", context.Canceled))
	if got := bare.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "Operation canceled") {
		t.Fatalf("menu cancellation: %q", got)
	}
	if !strings.Contains(wrapped.String(), "restore stage") {
		t.Fatalf("interrupted stage lost: %q", wrapped.String())
	}
}
