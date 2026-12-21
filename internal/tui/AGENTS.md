# TUI Components Package

Reusable BubbleTea components for terminal UIs. Stateless render functions + value-type models (immutable setters return copies).

## Architecture

**Import boundary**: Does NOT import `lipgloss` or `lipgloss/table` directly. Styles via `iostreams` (e.g., `iostreams.PanelStyle`), text via `internal/text`. Enforced by `import_boundary_test.go`.

**Allowed imports**: `charm.land/bubbletea/v2`, `charm.land/bubbles/v2/*`, `gopkg.in/yaml.v3` (map / struct-slice editors carry YAML values), `internal/iostreams`, `internal/text`.

**Style pattern**: Use `func(string) string` instead of `lipgloss.Style` in signatures. Inline via type inference: `style := iostreams.PanelStyle`.

**Qualified references**: styles `iostreams.HeaderStyle` / `PanelStyle` / `ListItemSelectedStyle`; colors `iostreams.ColorPrimary` / `ColorSuccess` / `ColorError`; layout helpers `iostreams.Stack()` / `Row()` / `FlexRow()`. Interactive components follow the BubbleTea `Init()` / `Update()` / `View()` pattern and run through `tui.RunProgram(ios, model)`.

**Composition principle**: TUI provides generic reusable components — it does NOT contain consumer-specific logic. If you need a special view that doesn't exist, create a generic one in tui that can be customized or expanded upon in the command layer package you need it in. For example, `RunDashboard` is a generic channel-driven dashboard; consumer packages implement `DashboardRenderer` to provide their domain-specific view. Importing bubbletea types for interface implementation is acceptable in consumer packages.

## Keys (`keys.go`)

`KeyMap` struct with `Quit`, `Up`, `Down`, `Left`, `Right`, `Enter`, `Escape`, `Help`, `Tab`. `DefaultKeyMap()`.

**Matchers** (take `tea.KeyPressMsg`, return bool): `IsQuit`, `IsUp`, `IsDown`, `IsLeft`, `IsRight`, `IsEnter`, `IsEscape`, `IsHelp`, `IsTab`

## Stateless Render Functions (`components.go`)

Stateless rendering helpers that compose `iostreams` styles into reusable visual elements. Use these instead of hand-rolling styled output in command code. Config types: `HeaderConfig`, `StatusConfig`, `ProgressConfig`, `TableConfig`, `KeyValuePair`.

| Function | Purpose |
|----------|---------|
| `RenderHeader(HeaderConfig)` | Title + optional subtitle + optional right-aligned timestamp |
| `RenderDashHeader(cs, DashHeaderConfig)` | Full-width dash-separated header bar (title + subtitle) |
| `RenderStatus(StatusConfig)` | Status indicator with colored symbol (uses `iostreams.StatusIndicator`) |
| `RenderBadge(text, ...render)` | Styled badge (default: `iostreams.BadgeStyle`) |
| `RenderCountBadge(count, label)` | Count + muted label (e.g., "3 containers") |
| `RenderProgress(ProgressConfig)` | Progress bar or fraction (supports bar mode and text mode) |
| `RenderDivider(width)` | Horizontal rule |
| `RenderLabeledDivider(label, width)` | Horizontal rule with centered label |
| `RenderLeftLabeledDivider(label, width)` | Horizontal rule with left-aligned label |
| `RenderEmptyState(message, width, height)` | Centered empty-state message |
| `RenderError(err, width)` | Error message with word wrapping |
| `RenderLabelValue(label, value)` | Single label: value pair |
| `RenderKeyValueTable(pairs, width)` | Aligned key-value table with colon separators |
| `RenderTable(TableConfig)` | Full table with headers, divider, and rows |
| `RenderPercentage(value)` | Color-coded percentage (muted < 60%, warning 60-80%, error >= 80%) |
| `RenderBytes(bytes)` | Human-readable byte sizes (B, KB, MB, GB) |
| `RenderTag(text, ...render)` | Single tag (default: `iostreams.TagStyle`) |
| `RenderTags(tags, ...render)` | Space-separated list of tags |

## Interactive Components

All models use value semantics — setters return new copies. Each implements only the BubbleTea methods it needs: `View()` always, plus `Update()`/`Init()` where the model handles input or ticks (`SpinnerModel`, `ViewportModel` have all three; `ListModel` has `Update`/`View`; `PanelModel`, `PanelGroup`, `StatusBarModel`, `HelpModel` are setters + `View`).

| Component | File | Key API |
|-----------|------|---------|
| `SpinnerModel` | `spinner.go` | `NewSpinner(type, label)`, `NewDefaultSpinner(label)`; types: `SpinnerDots/Line/MiniDots/Jump/Pulse/Points/Globe/Moon/Monkey`; setters `SetLabel`, `SetSpinnerType` |
| `PanelModel` | `panel.go` | `NewPanel(PanelConfig)` — bordered+focusable; setters `SetContent/Title/Focused/Width/Height/Padding`. Convenience: `RenderInfoPanel`, `RenderDetailPanel`, `RenderScrollablePanel` |
| `PanelGroup` | `panel.go` | `NewPanelGroup(...PanelModel)` — focus mgmt via `Add`, `FocusNext/Prev`, `Focus(idx)`, `FocusedPanel`, `RenderHorizontal/Vertical(gap)` |
| `ListModel` | `list.go` | `NewList(ListConfig)` with `ListItem` interface (`Title`/`Description`/`FilterValue`). `SimpleListItem` is the default impl. Navigation: `SelectNext/Prev/First/Last`, `Select(idx)`, `PageUp/Down` |
| `StatusBarModel` | `statusbar.go` | `NewStatusBar(width)` with left/center/right sections. Indicators: `ModeIndicator`, `ConnectionIndicator`, `TimerIndicator`, `CounterIndicator` |
| `ViewportModel` | `viewport.go` | `NewViewport(ViewportConfig)` — wraps `bubbles/viewport`. `SetContent/Size/Title`, `ScrollToTop/Bottom`, `AtTop/Bottom`, `ScrollPercent` |
| `HelpModel` | `help.go` | `NewHelp(HelpConfig)` + `RenderHelpBar`/`RenderHelpGrid`. Presets: `NavigationBindings/QuitBindings/AllBindings`, `HelpBinding(keys, desc)`, `QuickHelp(pairs...)` |

## RunProgram (`program.go`)

`RunProgram(ios, model, opts...) error` — runs BubbleTea with IOStreams and changes `model` in place; read the final state from the model you passed. Options: `WithAltScreen(bool)`, `WithMouseMotion(bool)`.

**`tui.Model`** (`Init() tea.Cmd`, `Update(tea.Msg) tea.Cmd`, `View() string`) is the contract `RunProgram` runs: `Update` changes the receiver, so root models, wizard pages and `FieldEditor` values are pointers. No `Update` method returns an interface; the wizard page constructors (`NewSelectPage`, `NewTextPage`, `NewConfirmPage`, `NewBrowserPage`) return the `WizardPage` interface. Components with value semantics keep `Update(msg) (Self, tea.Cmd)` with their own concrete type; the unexported generic `boxed[M]` puts one behind `Model` (see `RunDashboard`, `runProgressTTY`). Bubble Tea v2 root models return a `tea.View` that declares terminal modes; `RunProgram` adapts a `Model` to that root and sets the alternate screen and mouse mode from its options. Components return strings and never set terminal modes. `RunProgram` passes `ios.ColorProfile()` to Bubble Tea, which converts the 24-bit style output.

**Bubble Tea v2 keys**: match `tea.KeyPressMsg` (`tea.KeyMsg` is an interface that also covers key releases). Compare `msg.String()` (`"ctrl+c"`, `"esc"`, `"q"`; the space bar is `"space"`). In tests build keys with the helpers in `keys_test.go`: `keyCode(tea.KeyEnter)`, `keyRune('a')`, `keyCtrl('c')`, `keyText("up")`.

## Generic Progress Display (`progress.go`)

Multi-step progress display — BubbleTea for TTY, sequential text for plain. Zero domain knowledge; callbacks provide domain logic.

**Types**: `ProgressStepStatus` (`StepPending/Running/Complete/Cached/Error`), `ProgressStep`, `ProgressDisplayConfig`, `ProgressResult`

**Entry point**: `RunProgress(ios, mode, cfg, ch)` — mode: `"auto"`, `"plain"`, `"tty"`

**ProgressDisplayConfig fields**: `CompletionVerb` (default: "Completed"), `AltScreen` (default: false), `MaxVisible`, `LogLines`, `Title`, `Subtitle`

**Callbacks**: `IsInternal(name) bool`, `CleanName(name) string`, `ParseGroup(name) string`, `FormatDuration(d) string`, `OnLifecycle LifecycleHook`

**TTY mode**: Tree-based stage display — collapsed stages (`✓ name ── N steps`), expanded active stage with inline logs. High-water mark frame padding for BubbleTea inline renderer.

**Plain mode**: Sequential `[run]`/`[ok]`/`[fail]` lines, dedup on status transitions.

## Lifecycle Hooks (`hooks.go`)

`HookResult{Continue bool, Message string, Err error}` — controls post-hook flow. `LifecycleHook func(component, event string) HookResult`.

Threaded via config structs (e.g., `ProgressDisplayConfig.OnLifecycle`). Nil = no-op. Fires AFTER BubbleTea exits, BEFORE summary. Abort without error/message produces default error.

## Generic Dashboard (`dashboard.go`)

Reusable channel-driven BubbleTea dashboard framework. Consumer packages implement `DashboardRenderer` to provide domain-specific views.

**DashboardRenderer interface**: `ProcessEvent(ev any)` handles domain events from the channel. `View(cs *iostreams.ColorScheme, width int) string` renders dashboard content (framework handles help line and padding).

**DashboardConfig**: `HelpText` (e.g., `"q detach  ctrl+c stop"`).

**DashboardResult**: `Err` (display error), `Detached` (user pressed q/Esc), `Interrupted` (user pressed Ctrl+C).

**Entry point**: `RunDashboard(ios, renderer, cfg, ch)` — creates internal `dashboardModel`, runs BubbleTea via `RunProgram`, returns result.

**Key bindings**: `q`/`Esc` = detach, `Ctrl+C` = interrupt. Does NOT use the shared `IsQuit` matcher because detach and interrupt have different semantics.

**Internal model**: `Init()` → `waitForDashEvent(ch)`, `Update()` → key handling, window size, event dispatch to `renderer.ProcessEvent()`, channel close detection. `View()` → `renderer.View(cs, width)` + help line + high-water padding.

**Consumers**: Domain packages implement `DashboardRenderer` for their specific dashboards.

## TUI Struct (`tui.go`)

Factory noun for presentation layer. Commands receive eagerly; hooks registered post-construction via pointer sharing.

```go
func NewTUI(ios *iostreams.IOStreams) *TUI
func (t *TUI) RegisterHooks(hooks ...LifecycleHook)
func (t *TUI) RunProgress(mode string, cfg ProgressDisplayConfig, ch <-chan ProgressStep) ProgressResult
func (t *TUI) RunWizard(steps []WizardStep) (WizardResult, error)
func (t *TUI) IOStreams() *iostreams.IOStreams
```

Multiple hooks composed in order; first abort/error short-circuits.

## TablePrinter (`table.go`)

TTY-aware table rendering. Styled mode → `iostreams.RenderStyledTable` (`lipgloss/table`). Plain mode → `text/tabwriter`.

```go
tp := t.NewTable("IMAGE", "ID", "CREATED", "SIZE")
tp.AddRow("myapp:latest", "a1b2c3d4e5f6", "2 months ago", "256.00MB")
err := tp.Render()
```

**Constructor**: `(*TUI).NewTable(headers ...string) *TablePrinter`

**Methods**: `AddRow(cols ...string)`, `Len() int`, `Render() error`, `WithHeaderStyle(fn func(string) string) *TablePrinter`, `WithPrimaryStyle(fn func(string) string) *TablePrinter`, `WithCellStyle(fn func(string) string) *TablePrinter`

## Field Models (`fields.go`)

Three standalone BubbleTea field models. All use value semantics and share `FieldOption{Label, Description}`.

| Model | Constructor | Methods | Notes |
|-------|-------------|---------|-------|
| `SelectField` | `NewSelectField(id, prompt, options, defaultIdx)` | `Value`, `SelectedIndex`, `IsConfirmed`, `SetSize` | Arrow-key selection |
| `TextField` | `NewTextField(id, prompt, opts...)` | `Value`, `IsConfirmed`, `Err`, `SetSize` | Options: `WithPlaceholder/Default/Validator/Required` |
| `ConfirmField` | `NewConfirmField(id, prompt, defaultYes)` | `Value` ("yes"/"no"), `BoolValue`, `IsConfirmed`, `SetSize` | Left/Right/Tab toggle |

## StepperBar / WizardModel

- `RenderStepperBar(steps, width) string` (`stepper.go`) — horizontal step progress. `Step{Title, Value, State}` with states `StepPendingState/ActiveState/CompleteState/SkippedState`. Icons: `✓` complete, `◉` active, `○` pending.
- `WizardStep` / `WizardPage` (`wizard.go`, `wizardpage.go`) — multi-step form via `TUI.RunWizard(steps []WizardStep)` → `WizardResult{Values, Submitted}`. `WizardStep{ID, Title, Page, SkipIf, HelpKeys}` where `Page` is a `WizardPage` interface. Construct pages via `NewSelectPage`, `NewTextPage`, `NewConfirmPage`, `NewBrowserPage` (`wizardpage.go`). Navigation: Enter advance, Esc back, Ctrl+C cancel. `SkipIf` predicates respected in both directions.

## FieldBrowserModel (`fieldbrowser.go`)

Editor semantics, the mental model for layered config editing, and the store-editor checklist live in `internal/storeui/AGENTS.md`.

Generic tabbed field browser/editor. Domain-agnostic — no knowledge of stores, reflection, or config schemas. Used by `internal/storeui` to edit any `Store[T]`.

**Types**: `BrowserFieldKind` (`BrowserText/Bool/TriState/Select/Int/StringSlice/Duration/Map/StructSlice`; `BrowserTriState` is deprecated — it maps to `BrowserBool` and exists only to hold its iota slot), `BrowserField`, `BrowserLayerTarget`, `BrowserLayer`, `BrowserResult`, `BrowserConfig`. Constructor `NewFieldBrowser(cfg) *FieldBrowserModel` (pointer model); result via `.Result() BrowserResult{Saved, Cancelled, SavedCount}`.

Fields are grouped into tabs by top-level path key with sub-section headings for 3+ segment paths. Inline editing dispatches to `SelectField`/`TextField`/`ListEditorModel`/`TextareaEditorModel`/`KVEditorModel` based on kind — unless the field carries an `Editor func(label, value string) any` factory, which takes priority and must return a `FieldEditor` (anything else aborts back to browse with an error). Keys: `←/→` tabs, `↑/↓` navigate, `enter` edit, `d` delete (when `OnFieldDeleted` is wired), `esc/q/ctrl+c` quit.

## Inline Editors (`listeditor.go`, `textareaeditor.go`, `kveditor.go`, `itemlisteditor.go`)

`FieldEditor` (`fieldeditor.go`) is the contract of a custom editor that a `BrowserField.Editor` factory returns: `tui.Model` plus `Value()`/`IsConfirmed()`/`IsCancelled()`/`Err()`. The built-ins are value-type models with a `New<Kind>(label, value, ...)` constructor whose `Update` returns the same concrete type; the first three take a `With<Kind>Validator` option. `NewFieldEditor(editor)` wraps `KVEditorModel` or `ItemListEditorModel` as a `FieldEditor` for a factory.

| Editor | Value format | Browse keys | Edit keys | Notes |
|--------|-------------|-------------|-----------|-------|
| `ListEditorModel` | Comma-separated string | `a` add, `e` edit, `d/backspace` delete, `↑/↓` nav, `enter/esc` done | `enter` confirm, `esc` cancel | For `[]string` fields |
| `TextareaEditorModel` | Raw string | — (single mode) | `ctrl+s` save, `esc` cancel | Wraps `bubbles/textarea`; auto-sizes height |
| `KVEditorModel` | YAML map string | `a` add pair, `e` edit value, `E` edit key, `d/backspace` delete, `↑/↓` nav, `enter` done, `esc` cancel | `enter` confirm, `esc` cancel | Default for `BrowserMap` fields. Shows merged store state — duplicate key validation belongs at the write boundary, not here |
| `ItemListEditorModel` | YAML list-of-maps | `a` add, `e` edit, `d/backspace` delete, `↑/↓` nav, `enter` done, `esc` cancel | delegates to `FormEditorModel`: `tab/shift+tab` fields, `ctrl+s` confirm, `esc` cancel | `NewItemListEditor(label, value, []StructFieldDef)` — struct-slice items without domain knowledge. No validation yet: `Err()` always returns `""` and a YAML parse failure silently yields an empty list, so fix that before wiring it to a field |

Wizard TUI components (`WizardModel`, `RunWizard`) are documented in `.agents/skills/wizard-commands/SKILL.md`.
