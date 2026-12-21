package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/schmitthub/clawker/internal/iostreams"
)

// ProgramOption configures a BubbleTea program.
type ProgramOption func(*programOptions)

type programOptions struct {
	altScreen   bool
	mouseMotion bool
}

func defaultProgramOptions() programOptions {
	return programOptions{}
}

// WithAltScreen enables or disables the alternate screen buffer.
func WithAltScreen(enabled bool) ProgramOption {
	return func(o *programOptions) {
		o.altScreen = enabled
	}
}

// WithMouseMotion enables or disables mouse motion events.
func WithMouseMotion(enabled bool) ProgramOption {
	return func(o *programOptions) {
		o.mouseMotion = enabled
	}
}

// Model is the contract RunProgram runs: Update changes the receiver and
// View returns a string. Bubble Tea v2 moved terminal modes (alternate screen,
// mouse) onto the tea.View a root model returns; RunProgram adapts a Model to
// that root, so components stay composable and do not set terminal modes.
type Model interface {
	Init() tea.Cmd
	Update(msg tea.Msg) tea.Cmd
	View() string
}

// valueModel is a model with value semantics: Update returns the next value.
type valueModel[M any] interface {
	Init() tea.Cmd
	Update(msg tea.Msg) (M, tea.Cmd)
	View() string
}

// boxed holds a value-semantics model behind the Model contract.
type boxed[M valueModel[M]] struct {
	model M
}

func (b *boxed[M]) Init() tea.Cmd { return b.model.Init() }

func (b *boxed[M]) Update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	b.model, cmd = b.model.Update(msg)
	return cmd
}

func (b *boxed[M]) View() string { return b.model.View() }

// rootModel adapts a Model to tea.Model and declares the terminal modes.
type rootModel struct {
	model Model
	cfg   programOptions
}

func (r rootModel) Init() tea.Cmd { return r.model.Init() }

func (r rootModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	return r, r.model.Update(msg)
}

func (r rootModel) View() tea.View {
	v := tea.NewView(r.model.View())
	v.AltScreen = r.cfg.altScreen
	if r.cfg.mouseMotion {
		v.MouseMode = tea.MouseModeAllMotion
	}
	return v
}

// RunProgram creates and runs a BubbleTea program with the given IOStreams.
// The program changes model in place; read the final state from it.
func RunProgram(ios *iostreams.IOStreams, model Model, opts ...ProgramOption) error {
	cfg := defaultProgramOptions()
	for _, opt := range opts {
		opt(&cfg)
	}

	p := tea.NewProgram(rootModel{model: model, cfg: cfg},
		tea.WithInput(ios.In),
		tea.WithOutput(ios.ErrOut),
		// Follow this IOStreams' color detection (NO_COLOR, SetColorEnabled).
		tea.WithColorProfile(ios.ColorProfile()),
	)
	if _, err := p.Run(); err != nil {
		return fmt.Errorf("run terminal program: %w", err)
	}
	return nil
}
