package iostreams

import (
	"image/color"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestColorsAreDefined(t *testing.T) {
	colors := []struct {
		name  string
		color color.Color
	}{
		// Named colors (Layer 1)
		{"ColorBurntOrange", ColorBurntOrange},
		{"ColorDeepSkyBlue", ColorDeepSkyBlue},
		{"ColorEmerald", ColorEmerald},
		{"ColorAmber", ColorAmber},
		{"ColorHotPink", ColorHotPink},
		{"ColorDimGray", ColorDimGray},
		{"ColorOrchid", ColorOrchid},
		{"ColorSkyBlue", ColorSkyBlue},
		{"ColorCharcoal", ColorCharcoal},
		{"ColorGold", ColorGold},
		{"ColorOnyx", ColorOnyx},
		{"ColorSalmon", ColorSalmon},
		{"ColorJet", ColorJet},
		{"ColorGunmetal", ColorGunmetal},
		{"ColorSilver", ColorSilver},
		// Semantic theme (Layer 2)
		{"ColorPrimary", ColorPrimary},
		{"ColorSecondary", ColorSecondary},
		{"ColorSuccess", ColorSuccess},
		{"ColorWarning", ColorWarning},
		{"ColorError", ColorError},
		{"ColorMuted", ColorMuted},
		{"ColorHighlight", ColorHighlight},
		{"ColorInfo", ColorInfo},
		{"ColorDisabled", ColorDisabled},
		{"ColorSelected", ColorSelected},
		{"ColorBorder", ColorBorder},
		{"ColorAccent", ColorAccent},
		{"ColorBg", ColorBg},
		{"ColorBgAlt", ColorBgAlt},
		{"ColorSubtle", ColorSubtle},
	}

	for _, tt := range colors {
		t.Run(tt.name, func(t *testing.T) {
			assert.NotNil(t, tt.color, "%s should not be nil", tt.name)
		})
	}
}

func TestTextStylesAreDefined(t *testing.T) {
	tests := []struct {
		name   string
		render func() string
	}{
		{"TitleStyle", func() string { return TitleStyle.Render("test") }},
		{"SubtitleStyle", func() string { return SubtitleStyle.Render("test") }},
		{"ErrorStyle", func() string { return ErrorStyle.Render("test") }},
		{"SuccessStyle", func() string { return SuccessStyle.Render("test") }},
		{"WarningStyle", func() string { return WarningStyle.Render("test") }},
		{"MutedStyle", func() string { return MutedStyle.Render("test") }},
		{"HighlightStyle", func() string { return HighlightStyle.Render("test") }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.render()
			assert.Contains(t, result, "test")
		})
	}
}

func TestBorderStylesAreDefined(t *testing.T) {
	tests := []struct {
		name   string
		render func() string
	}{
		{"BorderStyle", func() string { return BorderStyle.Render("test") }},
		{"BorderActiveStyle", func() string { return BorderActiveStyle.Render("test") }},
		{"BorderMutedStyle", func() string { return BorderMutedStyle.Render("test") }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.render()
			assert.Contains(t, result, "test")
		})
	}
}

func TestComponentStylesAreDefined(t *testing.T) {
	tests := []struct {
		name   string
		render func() string
	}{
		{"HeaderStyle", func() string { return HeaderStyle.Render("test") }},
		{"HeaderTitleStyle", func() string { return HeaderTitleStyle.Render("test") }},
		{"HeaderSubtitleStyle", func() string { return HeaderSubtitleStyle.Render("test") }},
		{"PanelStyle", func() string { return PanelStyle.Render("test") }},
		{"PanelActiveStyle", func() string { return PanelActiveStyle.Render("test") }},
		{"PanelTitleStyle", func() string { return PanelTitleStyle.Render("test") }},
		{"ListItemStyle", func() string { return ListItemStyle.Render("test") }},
		{"ListItemSelectedStyle", func() string { return ListItemSelectedStyle.Render("test") }},
		{"ListItemDimStyle", func() string { return ListItemDimStyle.Render("test") }},
		{"HelpKeyStyle", func() string { return HelpKeyStyle.Render("test") }},
		{"HelpDescStyle", func() string { return HelpDescStyle.Render("test") }},
		{"HelpSeparatorStyle", func() string { return HelpSeparatorStyle.Render("test") }},
		{"LabelStyle", func() string { return LabelStyle.Render("test") }},
		{"ValueStyle", func() string { return ValueStyle.Render("test") }},
		{"CountStyle", func() string { return CountStyle.Render("test") }},
		{"StatusRunningStyle", func() string { return StatusRunningStyle.Render("test") }},
		{"StatusStoppedStyle", func() string { return StatusStoppedStyle.Render("test") }},
		{"StatusErrorStyle", func() string { return StatusErrorStyle.Render("test") }},
		{"StatusWarningStyle", func() string { return StatusWarningStyle.Render("test") }},
		{"StatusInfoStyle", func() string { return StatusInfoStyle.Render("test") }},
		{"BadgeStyle", func() string { return BadgeStyle.Render("test") }},
		{"BadgeSuccessStyle", func() string { return BadgeSuccessStyle.Render("test") }},
		{"BadgeWarningStyle", func() string { return BadgeWarningStyle.Render("test") }},
		{"BadgeErrorStyle", func() string { return BadgeErrorStyle.Render("test") }},
		{"BadgeMutedStyle", func() string { return BadgeMutedStyle.Render("test") }},
		{"DividerStyle", func() string { return DividerStyle.Render("test") }},
		{"EmptyStateStyle", func() string { return EmptyStateStyle.Render("test") }},
		{"StatusBarStyle", func() string { return StatusBarStyle.Render("test") }},
		{"TagStyle", func() string { return TagStyle.Render("test") }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.render()
			assert.Contains(t, result, "test")
		})
	}
}

func TestStatusStyleFunc(t *testing.T) {
	tests := []struct {
		name    string
		running bool
	}{
		{"running", true},
		{"stopped", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			style := StatusStyle(tt.running)
			result := style.Render("test")
			assert.Contains(t, result, "test")
		})
	}
}

func TestStatusTextFunc(t *testing.T) {
	tests := []struct {
		name     string
		running  bool
		contains string
	}{
		{"running", true, "RUNNING"},
		{"stopped", false, "STOPPED"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text := StatusText(tt.running)
			assert.Contains(t, text, tt.contains)
		})
	}
}

func TestStatusIndicatorFunc(t *testing.T) {
	tests := []struct {
		name       string
		status     string
		wantSymbol string
	}{
		{"running", "running", "\u25cf"},
		{"stopped", "stopped", "\u25cb"},
		{"exited", "exited", "\u25cb"},
		{"error", "error", "\u2717"},
		{"failed", "failed", "\u2717"},
		{"warning", "warning", "\u26a0"},
		{"pending", "pending", "\u25cb"},
		{"waiting", "waiting", "\u25cb"},
		{"unknown", "unknown", "\u25cb"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			style, symbol := StatusIndicator(tt.status)
			assert.Equal(t, tt.wantSymbol, symbol)
			result := style.Render("test")
			assert.Contains(t, result, "test")
		})
	}
}
