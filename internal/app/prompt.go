package app

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
)

type promptEcho uint8

const (
	promptPlain promptEcho = iota
	promptHidden
	promptDots
)

func prompt(in *os.File, out io.Writer, label string, echo promptEcho) string {
	return readPrompt(in, bufio.NewReader(in), out, label, echo)
}

func readPrompt(in *os.File, reader *bufio.Reader, out io.Writer, label string, echo promptEcho) string {
	maskedTerminal := echo != promptPlain && term.IsTerminal(in.Fd())
	if output, ok := out.(interface{ Fd() uintptr }); maskedTerminal && ok && term.IsTerminal(output.Fd()) {
		program := tea.NewProgram(newSecretPrompt(label, echo), tea.WithInput(in), tea.WithOutput(out))
		result, err := program.Run()
		if model, ok := result.(secretPrompt); err == nil && ok && model.submitted {
			return strings.TrimSpace(model.input.Value())
		}
		return ""
	}

	fmt.Fprint(out, label, " ")
	if maskedTerminal {
		value, _ := term.ReadPassword(in.Fd())
		fmt.Fprintln(out)
		return strings.TrimSpace(string(value))
	}
	value, _ := reader.ReadString('\n')
	return strings.TrimSpace(value)
}

type secretPrompt struct {
	input     textinput.Model
	submitted bool
}

func newSecretPrompt(label string, echo promptEcho) secretPrompt {
	input := textinput.New()
	input.Prompt = label + " "
	input.EchoMode = textinput.EchoNone
	if echo == promptDots {
		input.EchoMode = textinput.EchoPassword
		input.EchoCharacter = '•'
	}
	input.SetVirtualCursor(false)
	input.Focus()
	return secretPrompt{input: input}
}

func (m secretPrompt) Init() tea.Cmd { return nil }

func (m secretPrompt) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "enter":
			m.input.Blur()
			m.submitted = true
			return m, tea.Quit
		case "esc", "ctrl+c":
			m.input.Reset()
			m.input.Blur()
			return m, tea.Quit
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m secretPrompt) View() tea.View {
	if m.input.EchoMode == textinput.EchoNone {
		return tea.NewView(m.input.Prompt)
	}
	view := tea.NewView(m.input.View())
	view.Cursor = m.input.Cursor()
	return view
}
