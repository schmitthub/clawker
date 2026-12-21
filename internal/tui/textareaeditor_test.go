package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
)

func TestTextareaEditor_CtrlSSaves(t *testing.T) {
	m := NewTextareaEditor("script", "hello")
	m, _ = m.Update(keyCtrl('s'))
	assert.True(t, m.IsConfirmed())
	assert.False(t, m.IsCancelled())
}

func TestTextareaEditor_EscCancels(t *testing.T) {
	m := NewTextareaEditor("script", "hello")
	m, _ = m.Update(keyCode(tea.KeyEsc))
	assert.True(t, m.IsCancelled())
	assert.False(t, m.IsConfirmed())
}

func TestTextareaEditor_ViewShowsLabel(t *testing.T) {
	m := NewTextareaEditor("Post-Init Script", "echo hello")
	view := m.View()
	assert.Contains(t, view, "Post-Init Script")
	assert.Contains(t, view, "multiline editor")
	assert.Contains(t, view, "ctrl+s")
}
