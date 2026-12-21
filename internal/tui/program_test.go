package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/schmitthub/clawker/internal/iostreams"
	"github.com/stretchr/testify/assert"
)

// testModel is a minimal model for testing RunProgram. Init sends one
// message and then quits; Update records the message.
type testModel struct {
	received bool
}

type testMsg struct{}

func (m *testModel) Init() tea.Cmd {
	return tea.Sequence(func() tea.Msg { return testMsg{} }, tea.Quit)
}

func (m *testModel) Update(msg tea.Msg) tea.Cmd {
	if _, ok := msg.(testMsg); ok {
		m.received = true
	}
	return nil
}

func (m *testModel) View() string {
	return "test view"
}

func TestRunProgram(t *testing.T) {
	tio, _, _, _ := iostreams.Test()

	model := new(testModel)
	err := RunProgram(tio, model)
	assert.NoError(t, err)
	assert.True(t, model.received, "RunProgram must change the model in place")
}

func TestRunProgram_WithAltScreen(t *testing.T) {
	tio, _, _, _ := iostreams.Test()

	model := new(testModel)
	err := RunProgram(tio, model, WithAltScreen(true))
	assert.NoError(t, err)
	assert.True(t, model.received, "RunProgram must change the model in place")
}

func TestRunProgram_WithMouseMotion(t *testing.T) {
	tio, _, _, _ := iostreams.Test()

	model := new(testModel)
	err := RunProgram(tio, model, WithMouseMotion(true))
	assert.NoError(t, err)
	assert.True(t, model.received, "RunProgram must change the model in place")
}

func TestRunProgram_MultipleOptions(t *testing.T) {
	tio, _, _, _ := iostreams.Test()

	model := new(testModel)
	err := RunProgram(tio, model,
		WithAltScreen(true),
		WithMouseMotion(true),
	)
	assert.NoError(t, err)
	assert.True(t, model.received, "RunProgram must change the model in place")
}

func TestProgramOptions(t *testing.T) {
	opts := defaultProgramOptions()
	assert.False(t, opts.altScreen)
	assert.False(t, opts.mouseMotion)

	WithAltScreen(true)(&opts)
	assert.True(t, opts.altScreen)

	WithMouseMotion(true)(&opts)
	assert.True(t, opts.mouseMotion)
}
