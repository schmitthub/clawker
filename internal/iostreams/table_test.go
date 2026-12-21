package iostreams_test

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/schmitthub/clawker/internal/iostreams"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderStyledTable_Basic(t *testing.T) {
	ios, _, _, _ := iostreams.Test()

	ios.SetColorEnabled(true)

	output := ios.RenderStyledTable(
		[]string{"NAME", "STATUS", "IMAGE"},
		[][]string{
			{"web", "running", "nginx:latest"},
			{"db", "stopped", "postgres:16"},
		},
		nil,
	)

	// Headers should be uppercase
	assert.Contains(t, output, "NAME")
	assert.Contains(t, output, "STATUS")
	assert.Contains(t, output, "IMAGE")

	// Data should be present
	assert.Contains(t, output, "web")
	assert.Contains(t, output, "running")
	assert.Contains(t, output, "nginx:latest")
	assert.Contains(t, output, "db")
	assert.Contains(t, output, "stopped")
	assert.Contains(t, output, "postgres:16")

	// Should contain ANSI escapes (styled)
	assert.Contains(t, output, "\x1b[", "styled output should contain ANSI escapes")
}

func TestRenderStyledTable_UppercaseHeaders(t *testing.T) {
	ios, _, _, _ := iostreams.Test()

	ios.SetColorEnabled(true)

	output := ios.RenderStyledTable(
		[]string{"name", "status"},
		[][]string{{"web", "ok"}},
		nil,
	)

	// Lower-case input should become uppercase in output
	assert.Contains(t, output, "NAME")
	assert.Contains(t, output, "STATUS")
}

func TestRenderStyledTable_Empty(t *testing.T) {
	ios, _, _, _ := iostreams.Test()

	ios.SetColorEnabled(true)

	output := ios.RenderStyledTable(
		[]string{"NAME", "STATUS"},
		nil,
		nil,
	)

	// Headers should still render
	assert.Contains(t, output, "NAME")
	assert.Contains(t, output, "STATUS")
}

func TestRenderStyledTable_NoBorders(t *testing.T) {
	ios, _, _, _ := iostreams.Test()

	ios.SetColorEnabled(true)

	output := ios.RenderStyledTable(
		[]string{"A", "B"},
		[][]string{{"1", "2"}},
		nil,
	)

	// Should not contain border characters
	for _, ch := range []string{"│", "─", "┌", "┐", "└", "┘", "├", "┤", "┬", "┴", "┼", "|", "+", "-"} {
		assert.NotContains(t, output, ch, "should have no borders")
	}
}

func TestRenderStyledTable_FitsTermWidth(t *testing.T) {
	ios, _, _, _ := iostreams.Test()

	ios.SetColorEnabled(true)

	// Test data whose natural width (~110 chars) exceeds FakeTerm's 80-col
	// default, forcing the table to actually truncate/compress columns.
	output := ios.RenderStyledTable(
		[]string{"IMAGE", "ID", "CREATED", "SIZE"},
		[][]string{
			{"clawker-super-long-project-name-demo:latest", "sha256:a1b2c3d4e5f6g7h8i9j0", "2 months ago", "1256.00MB"},
			{"another-very-long-image-name-here:v2.3.1", "sha256:z9y8x7w6v5u4t3s2r1q0", "3 weeks ago", "512.00MB"},
		},
		nil,
	)

	// FakeTerm returns width=80; each line must not exceed that
	for _, line := range strings.Split(output, "\n") {
		if line == "" {
			continue
		}
		require.LessOrEqual(t, lipgloss.Width(line), 80,
			"line exceeds terminal width: %q", line)
	}
}
