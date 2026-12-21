# IOStreams Package

Testable I/O abstraction following the GitHub CLI pattern. Handles terminal detection, color output, progress indicators, paging, and alternate screen buffers.

## Domain: Terminal Behavior Layer

**Responsibility**: Standard terminal UX behavior built on top of capability detection.

| Layer | Package | Responsibility | Env Vars |
|-------|---------|----------------|----------|
| Capabilities | `term` | What the terminal supports | `TERM`, `COLORTERM`, `NO_COLOR` |
| **Behavior** | `iostreams` | Terminal UX (theme, progress, paging) | `CLAWKER_PAGER`, `PAGER` |
| App Config | `factory` | Clawker-specific preferences | `CLAWKER_SPINNER_DISABLED` |

The cascade: `term.FromEnv()` → `iostreams.System()` → `factory.ioStreams()`

## Core Pattern

All CLI commands access I/O through `f.IOStreams` from the Factory. Never create IOStreams directly.

```go
ios := f.IOStreams  // *iostreams.IOStreams
fmt.Fprintln(ios.Out, "data output")       // stdout for data (scripting)
fmt.Fprintln(ios.ErrOut, "Processing...")   // stderr for status (humans)
```

## Exported Types

### IOStreams

Main struct: `In io.Reader`, `Out io.Writer`, `ErrOut io.Writer`. Constructors: `System()` (production), `Test()` (external testing — returns `(*IOStreams, *bytes.Buffer, *bytes.Buffer, *bytes.Buffer)`, uses `mocks.FakeTerm{}`).

**Logging**: IOStreams does NOT carry a logger. Commands access logger via `f.Logger` (Factory lazy noun). See `internal/logger/AGENTS.md`.

### Test() (exported constructor)

`func Test() (*IOStreams, *bytes.Buffer, *bytes.Buffer, *bytes.Buffer)` — For external packages needing test IOStreams. Returns raw `*bytes.Buffer` pointers for in/out/errOut. Uses `mocks.FakeTerm{}` (from `internal/term/mocks`). Non-TTY, no color by default.

### ColorScheme

`NewColorScheme(enabled, theme)` or `ios.ColorScheme()`. Query: `Enabled()`, `Theme()`.

| Category | Methods |
|----------|---------|
| Concrete colors | `Red/Redf`, `Yellow/Yellowf`, `Green/Greenf`, `Blue/Bluef`, `Cyan/Cyanf`, `Magenta/Magentaf`, `BrandOrange/BrandOrangef` (deprecated, delegates to Primary/Primaryf) |
| Semantic colors | `Primary/f`, `Secondary/f`, `Accent/f`, `Success/f`, `Warning/f`, `Error/f`, `Info/f`, `Muted/f`, `Highlight/f`, `Disabled/f` |
| Text decoration | `Bold/f`, `Italic/f`, `Underline/f`, `Dim/f` |
| Icons | `SuccessIcon()`, `WarningIcon()`, `FailureIcon()`, `InfoIcon()` + `*WithColor(text)` variants |

All return unmodified string when disabled. Icons: Unicode+color or ASCII fallback (`[ok]`, `[warn]`).

## IOStreams Methods

**TTY**: `IsInputTTY()`, `IsStdoutTTY()`, `IsStderrTTY()`, `IsInteractive()` (stdin+stdout), `CanPrompt()` (interactive AND not NeverPrompt)

**Color**: `ColorEnabled()`, `SetColorEnabled(bool)`, `Is256ColorSupported()`, `IsTrueColorSupported()`, `ColorProfile()`, `ColorScheme()`, `DetectTerminalTheme()`, `TerminalTheme()` ("light"/"dark"/"none")

**Color conversion**: Lip Gloss v2 and glamour v2 always render 24-bit color; there is no global renderer. `ColorProfile()` maps this IOStreams' detection to a `colorprofile.Profile` (`NoTTY` when color is disabled). `ColorScheme` methods, `RenderStyledTable`, and `RenderMarkdown` convert their output to that profile. A package-level style rendered directly (`iostreams.PanelStyle.Render`) is not converted: use it only inside a Bubble Tea view (Bubble Tea converts), or when `ColorEnabled()` and `IsTrueColorSupported()` are both true. `NewColorScheme(enabled, theme)` gives 24-bit output; the scheme from `ios.ColorScheme()` converts its output to `ios.ColorProfile()`.

**Terminal Size**: `TerminalWidth()` (default 80)

**Markdown**: `RenderMarkdown(body string) string` (markdown.go) — renders a
markdown string to a styled terminal string via `glamour`, using a compact
`ansi.StyleConfig` (no document margin/padding, plain headings) for short inline
snippets like the changelog teaser. Color profile and dark/light theme follow
this IOStreams' own detection (honors `SetColorEnabled`/NO_COLOR); a disabled
scheme uses the ASCII base for plain text. Output is word-wrapped to the terminal
width, capped at a readable prose width (80 cols), via glamour's `WithWordWrap`
(falls back to a default off-TTY); glamour right-pads wrapped lines with fill
spaces, invisible in the terminal. Best-effort: returns the raw input on error.

### Spinners

```go
ios.StartSpinner(label)                            // braille spinner on stderr
ios.StartSpinnerWithType(SpinnerDots, label)       // specific spinner type
ios.StopSpinner()                                  // stop and clear line
ios.RunWithSpinner(label, func() error) error      // auto start/stop lifecycle
```

Types: `SpinnerBraille` (default), `SpinnerDots`, `SpinnerLine`, `SpinnerPulse`, `SpinnerGlobe`, `SpinnerMoon`. Pure functions: `SpinnerFrame(type, tick, label, cs)` renders a single frame; `SpinnerFrames(type) []string` returns all frame strings for a spinner type. Internal goroutine at 120ms, cyan, stderr. Text fallback: `CLAWKER_SPINNER_DISABLED=1`. Thread-safe.

### Progress Bar

`ios.NewProgressBar(total, label)` → `pb.Set(n)`, `pb.Increment()`, `pb.Finish()`. TTY: animated bar. Non-TTY: periodic 25% updates. Thread-safe, output to `ios.ErrOut`.

### Build Progress Display

**Moved to `internal/tui/progress.go`** — See `internal/tui/AGENTS.md` for full API. Uses BubbleTea for TTY mode, sequential text for plain mode. Entry point: `(*tui.TUI).RunProgress(ctx, cfg)` via Factory noun.

**Pager**: `SetPager(cmd)`, `GetPager()`, `StartPager()`, `StopPager()`. Precedence: `CLAWKER_PAGER` > `PAGER` > platform default. `System()` sets the pager from that order; `Test()` has none. `StartPager` changes `Out` only after the pager starts. When the user quits the pager early, writes succeed and the rest of the output is dropped.

**Alt Screen**: `SetAlternateScreenBufferEnabled(bool)`, `StartAlternateScreenBuffer()`, `StopAlternateScreenBuffer()`, `RefreshScreen()`

**Prompts**: `SetNeverPrompt(bool)`, `GetNeverPrompt()`

### Table Output

**Public API in `internal/tui/table.go`** — See `internal/tui/AGENTS.md` for full TablePrinter API.

**Styled rendering in `internal/iostreams/table.go`** — `RenderStyledTable(headers []string, rows [][]string, overrides *TableStyleOverrides) string` uses `lipgloss/table` with `StyleFunc` for per-cell styling. Headers are muted uppercase. First column uses brand color. All borders disabled. Column widths auto-sized to terminal width. Pass `nil` for overrides to use defaults.

**Table types**: `TableStyleFunc` (`func(string) string`) — per-cell style function. `TableStyleOverrides` (`Header`, `Primary`, `Cell` fields, all `TableStyleFunc`) — optional style overrides for header row, first column, and remaining cells.

```go
// Command-level API (via TUI Factory noun):
tp := f.TUI.NewTable("NAME", "STATUS", "IMAGE")
tp.AddRow("web", "running", "nginx:latest")
err := tp.Render()  // writes to ios.Out

// Direct rendering (internal to tui package):
output := ios.RenderStyledTable(headers, rows, nil)
```

## Layout Helpers (`layout.go`)

Lipgloss-based pure functions for composing visual output:

| Function | Purpose |
|----------|---------|
| `Stack(spacing, components...)` | Vertical stack with blank-line spacing, filters empty strings |
| `Row(spacing, components...)` | Horizontal arrangement, filters empty strings |
| `FlexRow(width, left, center, right)` | Three-section row with flexible padding |
| `CenterInRect(content, width, height)` | Center content in a rectangle |

## Color System (styles.go)

### Architecture: Two-layer palette

**Layer 1 — Named Colors**: Canonical hex values with X11/CSS names. These never change.

| Name | Hex | Origin |
|------|-----|--------|
| `ColorBurntOrange` | `#E8714A` | Warm orange (nearest: X11 Coral) |
| `ColorDeepSkyBlue` | `#00BFFF` | Exact X11/CSS: DeepSkyBlue |
| `ColorEmerald` | `#04B575` | Vivid green (nearest: X11 MediumSeaGreen) |
| `ColorAmber` | `#FFCC00` | Warm yellow (nearest: X11 Gold) |
| `ColorHotPink` | `#FF5F87` | Bright pink (nearest: X11 HotPink) |
| `ColorDimGray` | `#626262` | Near X11 DimGray |
| `ColorOrchid` | `#AD58B4` | Purple-pink (nearest: X11 MediumOrchid) |
| `ColorSkyBlue` | `#87CEEB` | Exact X11/CSS: SkyBlue |
| `ColorCharcoal` | `#4A4A4A` | Dark gray |
| `ColorGold` | `#FFD700` | Exact X11/CSS: Gold |
| `ColorOnyx` | `#3C3C3C` | Very dark gray |
| `ColorSalmon` | `#FF6B6B` | Warm pink-red (nearest: X11 Salmon) |
| `ColorJet` | `#1A1A1A` | Near-black |
| `ColorGunmetal` | `#2A2A2A` | Dark charcoal |
| `ColorSilver` | `#A0A0A0` | Muted silver (nearest: X11 DarkGray) |

**Layer 2 — Semantic Theme**: Intent-based aliases referencing Layer 1.

| Semantic | Maps To | Usage |
|----------|---------|-------|
| `ColorPrimary` | `ColorBurntOrange` | Brand, titles |
| `ColorSecondary` | `ColorDeepSkyBlue` | Supporting |
| `ColorSuccess` | `ColorEmerald` | Positive |
| `ColorWarning` | `ColorAmber` | Caution |
| `ColorError` | `ColorHotPink` | Errors |
| `ColorMuted` | `ColorDimGray` | Dimmed |
| `ColorHighlight` | `ColorOrchid` | Attention |
| `ColorInfo` | `ColorSkyBlue` | Informational |
| `ColorDisabled` | `ColorCharcoal` | Inactive |
| `ColorSelected` | `ColorGold` | Selection |
| `ColorBorder` | `ColorOnyx` | Borders |
| `ColorAccent` | `ColorSalmon` | Emphasis |
| `ColorBg` | `ColorJet` | Background |
| `ColorBgAlt` | `ColorGunmetal` | Alt background |
| `ColorSubtle` | `ColorSilver` | Subdued labels |

**Table styles**: `TableHeaderStyle` (muted foreground, no bold), `TablePrimaryColumnStyle` (`ColorPrimary` foreground). Used by `RenderStyledTable`.

**Status helpers**: `StatusStyle(running)`, `StatusText(running)`, `StatusIndicator(status string) (lipgloss.Style, string)` — return lipgloss style + symbol for a status. Lives in `iostreams` (styles.go), not `tui`.

**Rendering helpers**: `RenderFixedWidth(s string, width int) string` — renders text at fixed width via lipgloss, used by `tui.TablePrinter` to set column widths without importing lipgloss.

## Gotchas

- Always use `f.IOStreams`, never create directly
- Spinners/progress go to stderr, not stdout
- `Test()` returns non-TTY, non-interactive IOStreams — set `SetStdinTTY(true)` + `SetStdoutTTY(true)` for interactive test scenarios
- Call `StartPager()` before any output
- `CanPrompt()` false when `neverPrompt` set (CI)
- `Blue()` = BlueStyle (`ColorDeepSkyBlue`, no bold); `Primary()` = TitleStyle (`ColorPrimary` = `ColorBurntOrange`, bold)
- `tui/` uses `iostreams` styles and layout helpers by direct import (no re-export file)
- Prefer the semantic color methods (`cs.Primary` / `Success` / `Warning` / `Error` / `Info` / `Muted`) over raw colors (`cs.Red` / `Green` / `Yellow`) in command code
- Multi-step progress belongs to `f.TUI.RunProgress(...)` (live-display), not to iostreams spinners

## Text Utilities

**Moved to `internal/text/`** — See `internal/text/AGENTS.md` for the full API. Pure leaf package (stdlib only, no iostreams dependency).

## Import Boundary

Canonical source for all visual styling. Charm modules are the v2 generation at `charm.land/<name>/v2`. Can import: `lipgloss`, `lipgloss/table`, `glamour` (+ `glamour/ansi`, `glamour/styles`), `charmbracelet/colorprofile`, `internal/text`, `internal/term/mocks`, stdlib. Cannot import: `bubbletea`, `bubbles`, `internal/tui`, `internal/logger`, `rs/zerolog`. Only `internal/iostreams` imports `lipgloss` and `lipgloss/table`; `glamour` (which wraps lipgloss) is allowed here for the same reason — it is a CLI-output renderer, not interactive TUI. The `internal/term/mocks` import provides `FakeTerm` for the `Test()` constructor.
