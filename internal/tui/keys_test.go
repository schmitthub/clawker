package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
)

func TestDefaultKeyMap(t *testing.T) {
	km := DefaultKeyMap()

	// Verify all key bindings are defined
	assert.NotEmpty(t, km.Quit.Keys())
	assert.NotEmpty(t, km.Up.Keys())
	assert.NotEmpty(t, km.Down.Keys())
	assert.NotEmpty(t, km.Left.Keys())
	assert.NotEmpty(t, km.Right.Keys())
	assert.NotEmpty(t, km.Enter.Keys())
	assert.NotEmpty(t, km.Escape.Keys())
	assert.NotEmpty(t, km.Help.Keys())
	assert.NotEmpty(t, km.Tab.Keys())
}

func TestIsQuit(t *testing.T) {
	tests := []struct {
		name   string
		key    string
		isQuit bool
	}{
		{"q key", "q", true},
		{"ctrl+c", "ctrl+c", true},
		{"other key", "a", false},
		{"enter", "enter", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := keyText(tt.key)
			if tt.key == "ctrl+c" {
				msg = keyCtrl('c')
			} else if tt.key == "enter" {
				msg = keyCode(tea.KeyEnter)
			} else if tt.key == "q" {
				msg = keyRune('q')
			} else if tt.key == "a" {
				msg = keyRune('a')
			}
			assert.Equal(t, tt.isQuit, IsQuit(msg))
		})
	}
}

func TestIsUp(t *testing.T) {
	tests := []struct {
		name string
		key  string
		isUp bool
	}{
		{"up arrow", "up", true},
		{"k key", "k", true},
		{"other key", "a", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var msg tea.KeyPressMsg
			if tt.key == "up" {
				msg = keyCode(tea.KeyUp)
			} else if tt.key == "k" {
				msg = keyRune('k')
			} else {
				msg = keyText(tt.key)
			}
			assert.Equal(t, tt.isUp, IsUp(msg))
		})
	}
}

func TestIsDown(t *testing.T) {
	tests := []struct {
		name   string
		key    string
		isDown bool
	}{
		{"down arrow", "down", true},
		{"j key", "j", true},
		{"other key", "a", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var msg tea.KeyPressMsg
			if tt.key == "down" {
				msg = keyCode(tea.KeyDown)
			} else if tt.key == "j" {
				msg = keyRune('j')
			} else {
				msg = keyText(tt.key)
			}
			assert.Equal(t, tt.isDown, IsDown(msg))
		})
	}
}

func TestIsEnter(t *testing.T) {
	enterMsg := keyCode(tea.KeyEnter)
	otherMsg := keyRune('a')

	assert.True(t, IsEnter(enterMsg))
	assert.False(t, IsEnter(otherMsg))
}

func TestIsEscape(t *testing.T) {
	escMsg := keyCode(tea.KeyEsc)
	otherMsg := keyRune('a')

	assert.True(t, IsEscape(escMsg))
	assert.False(t, IsEscape(otherMsg))
}

func TestIsHelp(t *testing.T) {
	helpMsg := keyRune('?')
	otherMsg := keyRune('a')

	assert.True(t, IsHelp(helpMsg))
	assert.False(t, IsHelp(otherMsg))
}

func TestIsTab(t *testing.T) {
	tabMsg := keyCode(tea.KeyTab)
	otherMsg := keyRune('a')

	assert.True(t, IsTab(tabMsg))
	assert.False(t, IsTab(otherMsg))
}

// Key message builders for tests. They assign fields so that a test does not
// write a partial tea.KeyPressMsg literal.

// keyCode builds a key press for a special key such as tea.KeyEnter.
func keyCode(code rune) tea.KeyPressMsg {
	var k tea.KeyPressMsg
	k.Code = code
	return k
}

// keyRune builds a key press for a printable character.
func keyRune(r rune) tea.KeyPressMsg {
	k := keyCode(r)
	k.Text = string(r)
	return k
}

// keyCtrl builds a ctrl+<r> key press.
func keyCtrl(r rune) tea.KeyPressMsg {
	k := keyCode(r)
	k.Mod = tea.ModCtrl
	return k
}

// keyText builds a key press that carries only text.
func keyText(s string) tea.KeyPressMsg {
	var k tea.KeyPressMsg
	k.Text = s
	return k
}
