package presentation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/muesli/cancelreader"
	"github.com/sungphan/DBVault/internal/onboarding"
	"github.com/sungphan/DBVault/internal/security"
	"golang.org/x/term"
)

// CanPrompt is a shared policy: input and the prompt stream must both be TTYs.
// Machine output, quiet mode and explicit automation never open a prompt.
func CanPrompt(in io.Reader, out io.Writer, nonInteractive, machine, quiet bool) bool {
	f, ok := in.(interface{ Fd() uintptr })
	return ok && PromptAllowed(term.IsTerminal(int(f.Fd())), Detect(out).TTY, nonInteractive, machine, quiet)
}

func PromptAllowed(inputTTY, outputTTY, nonInteractive, machine, quiet bool) bool {
	return inputTTY && outputTTY && !nonInteractive && !machine && !quiet
}

type TerminalPrompter struct {
	In       io.Reader
	Out      io.Writer
	NoColor  bool
	Redactor *security.Redactor
}

func (p *TerminalPrompter) run(ctx context.Context, field huh.Field) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	keys := huh.NewDefaultKeyMap()
	keys.Quit.SetKeys("esc", "ctrl+c")
	keys.Quit.SetHelp("esc/ctrl+c", "cancel")
	keys.Select.Up.SetHelp("up/k", "up")
	keys.Select.Down.SetHelp("down/j", "down")
	form := huh.NewForm(huh.NewGroup(field)).WithInput(p.In).WithOutput(promptOutput(p.Out)).WithTheme(p.theme()).WithKeyMap(keys)
	// No alternate-screen or mouse options: each question is an inline form.
	err := form.RunWithContext(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, huh.ErrUserAborted) {
		return context.Canceled
	}
	return err
}

// promptOutput unwraps LockedWriter: Bubble Tea reads the terminal size only
// from a real terminal file and otherwise draws nothing. Prompts have no
// concurrent writers, so they do not need the lock.
func promptOutput(w io.Writer) io.Writer {
	for {
		locked, ok := w.(*LockedWriter)
		if !ok {
			return w
		}
		w = locked.Writer
	}
}

// theme ignores the detected background: the palette uses basic ANSI colors
// that the terminal itself maps for light and dark schemes.
func (p *TerminalPrompter) theme() huh.Theme {
	styles := p.themeStyles()
	return huh.ThemeFunc(func(bool) *huh.Styles { return styles })
}

func (p *TerminalPrompter) themeStyles() *huh.Styles {
	theme := &huh.Styles{}
	theme.FieldSeparator = lipgloss.NewStyle().SetString("\n")
	theme.Focused.SelectSelector = lipgloss.NewStyle().SetString("> ")
	theme.Focused.ErrorIndicator = lipgloss.NewStyle().SetString("! ")
	theme.Focused.NextIndicator = lipgloss.NewStyle().SetString(">")
	theme.Focused.PrevIndicator = lipgloss.NewStyle().SetString("<")
	theme.Focused.FocusedButton = lipgloss.NewStyle().Underline(true).Padding(0, 1).MarginRight(1)
	theme.Focused.BlurredButton = lipgloss.NewStyle().Padding(0, 1)
	if p.color() {
		s := newStyles(true)
		theme.Focused.Title = s.accent
		theme.Focused.SelectSelector = s.accent.SetString("> ")
		theme.Focused.SelectedOption = s.accent
		theme.Focused.ErrorMessage = s.failure
		theme.Focused.Description = s.muted
	}
	theme.Blurred = theme.Focused
	return theme
}

func (p *TerminalPrompter) color() bool {
	_, disabled := os.LookupEnv("NO_COLOR")
	return !p.NoColor && !disabled && os.Getenv("TERM") != "dumb"
}
func (p *TerminalPrompter) Select(ctx context.Context, title string, choices []onboarding.Choice, value string) (string, error) {
	if os.Getenv("TERM") == "dumb" {
		return p.numberedSelect(ctx, title, "", choices, value)
	}
	err := p.run(ctx, huh.NewSelect[string]().Title(title).Options(p.options(choices)...).Value(&value))
	return value, err
}

// SelectList scrolls within height rows and filters after "/": the filter
// replaces the title while typing, arrows move and Enter picks the highlighted
// match. Esc/Ctrl+C cancel, as in every other prompt.
func (p *TerminalPrompter) SelectList(ctx context.Context, title, header string, choices []onboarding.Choice, value string, height int) (string, error) {
	if os.Getenv("TERM") == "dumb" {
		return p.numberedSelect(ctx, title, header, choices, value)
	}
	field := p.backupSelect(title, choices, &value)
	if header != "" {
		// The description sits between the title and the options, two
		// columns in, so it lines up with labels after the "> " selector.
		field.Description("  " + p.clean(header))
	}
	if height > 0 {
		field.Height(height)
	}
	err := p.run(ctx, pasteFilterSelect{field})
	return value, err
}

// pasteFilterSelect refreshes filter matches after a paste. Huh v2 recomputes
// them only on key presses, so a pasted backup name would not narrow the list
// until another key arrived and Enter would pick the stale highlighted row.
type pasteFilterSelect struct{ *huh.Select[string] }

// refreshKey is bound by neither the select nor its filter input and carries
// no text, so it only triggers the select's match recomputation.
var refreshKey = tea.KeyPressMsg{Code: tea.KeyF63}

func (s pasteFilterSelect) Update(msg tea.Msg) (huh.Model, tea.Cmd) {
	_, cmd := s.Select.Update(msg)
	if _, ok := msg.(tea.PasteMsg); ok {
		_, refresh := s.Select.Update(refreshKey)
		cmd = tea.Batch(cmd, refresh)
	}
	return s, cmd
}

// Huh filters the entire key. The width-limited first line is the visible row.
func (p *TerminalPrompter) backupSelect(title string, choices []onboarding.Choice, value *string) *huh.Select[string] {
	options := make([]huh.Option[string], len(choices))
	for i, choice := range choices {
		options[i] = huh.NewOption(p.clean(choice.Label)+"\n"+p.clean(choice.Value), choice.Value)
	}
	label := func(key string) string {
		text, _, _ := strings.Cut(key, "\n")
		return text
	}
	theme := p.themeStyles()
	theme.Focused.SelectedOption = theme.Focused.SelectedOption.Transform(label)
	theme.Focused.UnselectedOption = theme.Focused.UnselectedOption.Transform(label)
	theme.Blurred = theme.Focused
	const hint = " (/ to filter)"
	title = TruncateMiddle(p.clean(title), max(1, Detect(p.Out).Width-len(hint)-1), "...")
	field := huh.NewSelect[string]().Title(title + hint).Options(options...).Value(value)
	field.WithTheme(huh.ThemeFunc(func(bool) *huh.Styles { return theme }))
	return field
}

func (p *TerminalPrompter) options(choices []onboarding.Choice) []huh.Option[string] {
	options := make([]huh.Option[string], len(choices))
	for i, c := range choices {
		options[i] = huh.NewOption(p.clean(c.Label), c.Value)
	}
	return options
}

func (p *TerminalPrompter) numberedSelect(ctx context.Context, title, header string, choices []onboarding.Choice, value string) (string, error) {
	p.Message(title)
	digits := len(strconv.Itoa(len(choices)))
	if header != "" {
		p.Message(strings.Repeat(" ", digits+4) + header)
	}
	defaultIndex := 1
	for i, choice := range choices {
		p.Message(fmt.Sprintf("  %*d. %s", digits, i+1, choice.Label))
		if choice.Value == value {
			defaultIndex = i + 1
		}
	}
	for {
		answer, err := p.plainInput(ctx, "Choice number", strconv.Itoa(defaultIndex), false)
		if err != nil {
			return "", err
		}
		i, err := strconv.Atoi(answer)
		if err == nil && i >= 1 && i <= len(choices) {
			return choices[i-1].Value, nil
		}
		p.Message("Enter one of the listed numbers.")
	}
}
func (p *TerminalPrompter) Input(ctx context.Context, title, value string) (string, error) {
	if os.Getenv("TERM") == "dumb" {
		return p.plainInput(ctx, title, value, false)
	}
	err := p.run(ctx, huh.NewInput().Title(title).Value(&value).Validate(func(s string) error {
		if strings.ContainsAny(s, "\x00\r\n\x1b") {
			return fmt.Errorf("control characters are not allowed")
		}
		return nil
	}))
	return value, err
}
func (p *TerminalPrompter) Secret(ctx context.Context, title string) (string, error) {
	if os.Getenv("TERM") == "dumb" {
		return p.plainInput(ctx, title, "", true)
	}
	var value string
	err := p.run(ctx, huh.NewInput().Title(title).Value(&value).EchoMode(huh.EchoModePassword).Validate(func(s string) error {
		if s == "" {
			return fmt.Errorf("a nonempty password is required for the connection test")
		}
		return nil
	}))
	return value, err
}
func (p *TerminalPrompter) Confirm(ctx context.Context, title string, value bool) (bool, error) {
	if os.Getenv("TERM") == "dumb" {
		fallback := "no"
		if value {
			fallback = "yes"
		}
		for {
			answer, err := p.plainInput(ctx, title+" (yes/no)", fallback, false)
			if err != nil {
				return false, err
			}
			switch strings.ToLower(answer) {
			case "y", "yes":
				return true, nil
			case "n", "no":
				return false, nil
			}
			p.Message("Enter yes or no.")
		}
	}
	err := p.run(ctx, huh.NewConfirm().Title(title).Value(&value))
	return value, err
}

// Minimal numbered fallback for TERM=dumb. It needs no cursor rendering or
// Unicode. The cancellable terminal reader restores terminal mode on every exit.
func (p *TerminalPrompter) plainInput(ctx context.Context, title, fallback string, secret bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f, ok := p.In.(*os.File)
	if !ok {
		return "", fmt.Errorf("plain prompts require a terminal; use --non-interactive with flags")
	}
	state, err := term.MakeRaw(int(f.Fd()))
	if err != nil {
		return "", err
	}
	defer term.Restore(int(f.Fd()), state)
	r, err := cancelreader.NewReader(f)
	if err != nil {
		return "", err
	}
	defer r.Close()
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
			r.Cancel()
		case <-done:
		}
	}()
	defer func() { close(done); <-stopped }()
	if fallback != "" {
		title += " [" + fallback + "]"
	}
	fmt.Fprint(p.Out, title+": ")
	var input []byte
	defer func() {
		if secret {
			clear(input)
		}
	}()
	var b [1]byte
	for {
		_, err := r.Read(b[:])
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return "", context.Canceled
			}
			return "", err
		}
		switch b[0] {
		case 3, 27:
			fmt.Fprint(p.Out, "\r\n")
			return "", context.Canceled
		case '\r', '\n':
			fmt.Fprint(p.Out, "\r\n")
			if len(input) == 0 {
				return fallback, nil
			}
			return string(input), nil
		case 8, 127:
			if len(input) > 0 {
				_, size := utf8.DecodeLastRune(input)
				input = input[:len(input)-size]
				fmt.Fprint(p.Out, "\b \b")
			}
		default:
			if b[0] < 32 || len(input) >= 4096 {
				continue
			}
			input = append(input, b[0])
			if secret {
				fmt.Fprint(p.Out, "*")
			} else {
				fmt.Fprint(p.Out, string(b[:]))
			}
		}
	}
}
func (p *TerminalPrompter) Message(message string) {
	fmt.Fprintln(p.Out, p.clean(message))
}

// Warning prints a highlighted warning line; without color it keeps a textual
// marker so the emphasis survives NO_COLOR, --no-color and TERM=dumb.
func (p *TerminalPrompter) Warning(message string) {
	color := p.color()
	text := symbol("warning", color && Detect(p.Out).Unicode) + " " + p.clean(message)
	if color {
		text = newStyles(true).warning.Render(text)
	}
	fmt.Fprintln(p.Out, text)
}

func (p *TerminalPrompter) clean(message string) string {
	if p.Redactor != nil {
		message = p.Redactor.Text(message)
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, message)
}
