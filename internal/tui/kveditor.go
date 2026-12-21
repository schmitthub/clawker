package tui

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"gopkg.in/yaml.v3"

	"github.com/schmitthub/clawker/internal/iostreams"
	"github.com/schmitthub/clawker/internal/text"
)

// kvInputMargin is the width that the text input leaves for indentation.
const kvInputMargin = 8

// kvEditorState tracks what the user is doing in the KV editor.
type kvEditorState int

const (
	kvBrowsing   kvEditorState = iota
	kvEditingKey               // editing an existing key inline
	kvEditingVal               // editing an existing value inline
	kvAddingKey                // adding a new pair — entering the key
	kvAddingVal                // adding a new pair — entering the value
)

type kvPair struct {
	Key   string
	Value string
}

// KVEditorModel lets the user manage a map[string]string by navigating,
// editing, deleting, and adding key-value pairs.
//
// Input: a label and a YAML-formatted string value (marshaled map[string]string).
// Output: Value() returns the edited YAML string.
//
// The default [FieldBrowserModel] dispatch uses this as the built-in editor for
// [BrowserMap] fields. It can also be wired as a custom editor via the Editor
// factory on [storeui.Override] for domain adapters that need a different map UI.
type KVEditorModel struct {
	label      string
	pairs      []kvPair
	cursor     int
	state      kvEditorState
	input      textinput.Model
	pendingKey string // key being added (held between kvAddingKey → kvAddingVal)
	confirmed  bool
	cancelled  bool
	width      int
	height     int
	validator  func(string) error // optional external validator run on confirm
	errMsg     string             // validation error shown inline
}

// KVEditorOption is a functional option for configuring a KVEditorModel.
type KVEditorOption func(*KVEditorModel)

// WithKVValidator sets a validation function called when the user confirms
// the entire map. If the function returns an error, the editor displays it
// and does not confirm.
func WithKVValidator(fn func(string) error) KVEditorOption {
	return func(m *KVEditorModel) {
		m.validator = fn
	}
}

// NewKVEditor creates a KV editor from a label and YAML-formatted map string.
func NewKVEditor(label string, value string, opts ...KVEditorOption) KVEditorModel {
	ti := textinput.New()
	ti.Focus()
	ti.SetWidth(defaultEditorInputWidth)

	var parseErr string
	var m map[string]string
	if value != "" {
		if err := yaml.Unmarshal([]byte(value), &m); err != nil {
			parseErr = fmt.Sprintf("could not parse value: %s", err)
		}
	}

	// Sort keys for stable display order.
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	pairs := make([]kvPair, len(keys))
	for i, k := range keys {
		pairs[i] = kvPair{Key: k, Value: m[k]}
	}

	kv := KVEditorModel{
		label:  label,
		pairs:  pairs,
		state:  kvBrowsing,
		input:  ti,
		width:  80,
		errMsg: parseErr,
	}
	for _, opt := range opts {
		opt(&kv)
	}
	return kv
}

func (m KVEditorModel) Init() tea.Cmd { return nil }

func (m KVEditorModel) Update(msg tea.Msg) (KVEditorModel, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.width = size.Width
		m.height = size.Height
		m.input.SetWidth(max(size.Width-kvInputMargin, 1))
		return m, nil
	}

	if m.state == kvBrowsing {
		return m.updateBrowsing(msg)
	}
	return m.updateEditing(msg)
}

func (m KVEditorModel) updateBrowsing(msg tea.Msg) (KVEditorModel, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	// Any key clears the previous error so it doesn't linger.
	m.errMsg = ""

	switch {
	case IsEnter(key):
		return m.confirm(), nil
	case IsEscape(key), key.String() == keyCtrlC:
		m.cancelled = true
	case IsUp(key):
		m.cursor = max(m.cursor-1, 0)
	case IsDown(key):
		m.cursor = max(min(m.cursor+1, len(m.pairs)-1), 0)
	case key.String() == "e":
		return m.startPairEdit(kvEditingVal)
	case key.String() == "E":
		return m.startPairEdit(kvEditingKey)
	case key.String() == "a":
		m.state = kvAddingKey
		m.pendingKey = ""
		m.input.SetValue("")
		m.input.Placeholder = "key"
		return m, textinput.Blink
	case key.String() == "d", key.String() == keyBackspace:
		return m.deletePair(), nil
	}
	return m, nil
}

// confirm runs the external validator and accepts the edit when it passes.
func (m KVEditorModel) confirm() KVEditorModel {
	if m.validator != nil {
		if err := m.validator(m.Value()); err != nil {
			m.errMsg = err.Error()
			return m
		}
	}
	m.confirmed = true
	return m
}

// startPairEdit opens the text input on the key or the value of the selected pair.
func (m KVEditorModel) startPairEdit(state kvEditorState) (KVEditorModel, tea.Cmd) {
	if len(m.pairs) == 0 {
		return m, nil
	}
	current := m.pairs[m.cursor].Value
	if state == kvEditingKey {
		current = m.pairs[m.cursor].Key
	}
	m.state = state
	m.input.SetValue(current)
	m.input.CursorEnd()
	return m, textinput.Blink
}

// deletePair removes the selected pair and keeps the cursor in range.
func (m KVEditorModel) deletePair() KVEditorModel {
	if len(m.pairs) == 0 {
		return m
	}
	m.pairs = append(m.pairs[:m.cursor], m.pairs[m.cursor+1:]...)
	m.cursor = max(min(m.cursor, len(m.pairs)-1), 0)
	return m
}

func (m KVEditorModel) updateEditing(msg tea.Msg) (KVEditorModel, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		// Any key clears the previous error so it doesn't linger.
		m.errMsg = ""

		switch {
		case IsEnter(key):
			return m.acceptInput()
		case IsEscape(key):
			m.pendingKey = ""
			m.state = kvBrowsing
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// acceptInput applies the text input to the pair that the current state edits.
func (m KVEditorModel) acceptInput() (KVEditorModel, tea.Cmd) {
	val := strings.TrimSpace(m.input.Value())
	switch m.state {
	case kvEditingKey:
		if val != "" {
			m.pairs[m.cursor].Key = val
		}
	case kvEditingVal:
		m.pairs[m.cursor].Value = val
	case kvAddingKey:
		if val != "" {
			m.pendingKey = val
			m.state = kvAddingVal
			m.input.SetValue("")
			m.input.Placeholder = "value"
			return m, textinput.Blink
		}
	case kvAddingVal:
		m.pairs = append(m.pairs, kvPair{Key: m.pendingKey, Value: val})
		m.cursor = len(m.pairs) - 1
		m.pendingKey = ""
	case kvBrowsing:
	}
	m.state = kvBrowsing
	return m, nil
}

func (m KVEditorModel) View() string {
	promptStyle := iostreams.PanelTitleStyle
	selectedStyle := iostreams.ListItemSelectedStyle
	mutedStyle := iostreams.MutedStyle
	helpKeyStyle := iostreams.HelpKeyStyle
	helpDescStyle := iostreams.HelpDescStyle

	var b strings.Builder

	// Header
	b.WriteString("  ")
	b.WriteString(promptStyle.Render(m.label))
	b.WriteString("  ")
	b.WriteString(mutedStyle.Render("(key-value editor)"))
	b.WriteString("\n\n")

	if len(m.pairs) == 0 && m.state == kvBrowsing {
		b.WriteString("    ")
		b.WriteString(mutedStyle.Render("(empty)"))
		b.WriteString("\n")
	}

	// Find max key width for alignment.
	maxKeyLen := 0
	for _, p := range m.pairs {
		if len(p.Key) > maxKeyLen {
			maxKeyLen = len(p.Key)
		}
	}
	if maxKeyLen < 4 {
		maxKeyLen = 4
	}

	for i, p := range m.pairs {
		selected := i == m.cursor

		if selected && m.state == kvEditingKey {
			b.WriteString("  > ")
			b.WriteString(m.input.View())
			b.WriteString(mutedStyle.Render(" = " + p.Value))
			b.WriteString("\n")
			continue
		}

		if selected && m.state == kvEditingVal {
			b.WriteString("  > ")
			b.WriteString(text.PadRight(p.Key, maxKeyLen))
			b.WriteString(" = ")
			b.WriteString(m.input.View())
			b.WriteString("\n")
			continue
		}

		line := text.PadRight(p.Key, maxKeyLen) + " = " + p.Value
		if selected {
			b.WriteString("  > ")
			b.WriteString(selectedStyle.Render(line))
		} else {
			b.WriteString("    ")
			b.WriteString(line)
		}
		b.WriteString("\n")
	}

	// Adding state
	if m.state == kvAddingKey {
		b.WriteString("  + ")
		b.WriteString(m.input.View())
		b.WriteString(mutedStyle.Render(" = ..."))
		b.WriteString("\n")
	}
	if m.state == kvAddingVal {
		b.WriteString("  + ")
		b.WriteString(text.PadRight(m.pendingKey, maxKeyLen))
		b.WriteString(" = ")
		b.WriteString(m.input.View())
		b.WriteString("\n")
	}

	// Validation error
	if m.errMsg != "" {
		b.WriteString("\n  ")
		b.WriteString(renderValidationError(m.errMsg))
	}

	// Help bar
	b.WriteString("\n  ")
	switch m.state {
	case kvBrowsing:
		b.WriteString(helpKeyStyle.Render("a"))
		b.WriteString(helpDescStyle.Render(" add"))
		b.WriteString("  ")
		if len(m.pairs) > 0 {
			b.WriteString(helpKeyStyle.Render("e"))
			b.WriteString(helpDescStyle.Render(" edit value"))
			b.WriteString("  ")
			b.WriteString(helpKeyStyle.Render("E"))
			b.WriteString(helpDescStyle.Render(" edit key"))
			b.WriteString("  ")
			b.WriteString(helpKeyStyle.Render("d"))
			b.WriteString(helpDescStyle.Render(" delete"))
			b.WriteString("  ")
		}
		b.WriteString(helpKeyStyle.Render("enter"))
		b.WriteString(helpDescStyle.Render(" done"))
		b.WriteString("  ")
		b.WriteString(helpKeyStyle.Render("esc"))
		b.WriteString(helpDescStyle.Render(" cancel"))
	default:
		b.WriteString(helpKeyStyle.Render("enter"))
		b.WriteString(helpDescStyle.Render(" confirm"))
		b.WriteString("  ")
		b.WriteString(helpKeyStyle.Render("esc"))
		b.WriteString(helpDescStyle.Render(" cancel"))
	}

	return b.String()
}

// Value returns the current pairs as a YAML-formatted string.
// When duplicate keys exist (valid in the editor — the user may save different
// keys to different layers), the last occurrence wins in the output map.
func (m KVEditorModel) Value() string {
	if len(m.pairs) == 0 {
		return ""
	}
	out := make(map[string]string, len(m.pairs))
	for _, p := range m.pairs {
		out[p.Key] = p.Value
	}
	data, err := yaml.Marshal(out)
	if err != nil {
		// map[string]string should always marshal; surface the error visibly
		// rather than returning empty string and silently losing data.
		return fmt.Sprintf("# marshal error: %s", err)
	}
	return strings.TrimSpace(string(data))
}

// IsConfirmed returns true if the user accepted the map.
func (m KVEditorModel) IsConfirmed() bool { return m.confirmed }

// IsCancelled returns true if the user cancelled editing.
func (m KVEditorModel) IsCancelled() bool { return m.cancelled }

// Err returns the current validation error message, or empty string if none.
func (m KVEditorModel) Err() string { return m.errMsg }
