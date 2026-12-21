package iostreams_test

import (
	"fmt"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/schmitthub/clawker/internal/iostreams"
)

func TestColorProfile(t *testing.T) {
	ios, _, out, _ := iostreams.Test()
	assert.Equal(t, colorprofile.NoTTY, ios.ColorProfile(), "color disabled")

	// FakeTerm reports no 256-color and no truecolor support.
	ios.SetColorEnabled(true)
	assert.Equal(t, colorprofile.ANSI, ios.ColorProfile(), "color enabled, basic terminal")

	// The package styles render 24-bit color. ColorScheme converts it to the
	// terminal's profile; a standalone scheme has no terminal and does not.
	_, err := fmt.Fprint(ios.Out, ios.ColorScheme().Red("x"))
	require.NoError(t, err)
	assert.NotContains(t, out.String(), "38;2;", "24-bit sequence must be converted")
	assert.Contains(t, out.String(), "\x1b[", "color must remain")
	assert.Contains(t, iostreams.NewColorScheme(true, "dark").Red("x"), "38;2;")
}

func TestRenderStyledTable_ConvertsColor(t *testing.T) {
	ios, _, out, _ := iostreams.Test()
	ios.SetColorEnabled(true)

	_, err := fmt.Fprint(ios.Out, ios.RenderStyledTable([]string{"NAME"}, [][]string{{"web"}}, nil))
	require.NoError(t, err)
	assert.NotContains(t, out.String(), "38;2;")
	assert.Contains(t, out.String(), "\x1b[")
}
