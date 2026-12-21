package iostreams

import (
	"bytes"

	"github.com/charmbracelet/colorprofile"
)

// ColorProfile maps this IOStreams' color capabilities to a color profile.
// Lip Gloss v2 styles always render 24-bit color; the output layer converts
// that to what the terminal supports. A disabled color scheme (NO_COLOR,
// non-TTY, explicit override) gives NoTTY, which removes all escape codes.
func (s *IOStreams) ColorProfile() colorprofile.Profile {
	switch {
	case !s.ColorEnabled():
		return colorprofile.NoTTY
	case s.IsTrueColorSupported():
		return colorprofile.TrueColor
	case s.Is256ColorSupported():
		return colorprofile.ANSI256
	default:
		return colorprofile.ANSI
	}
}

// downsample converts the escape codes in str to the given color profile.
func downsample(p colorprofile.Profile, str string) string {
	if p == colorprofile.TrueColor {
		return str
	}
	var buf bytes.Buffer
	w := colorprofile.Writer{Forward: &buf, Profile: p}
	if _, err := w.WriteString(str); err != nil {
		return str // a bytes.Buffer write does not fail; an invalid profile leaves str as rendered
	}
	return buf.String()
}
