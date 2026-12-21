package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/schmitthub/clawker/internal/iostreams"
	"github.com/schmitthub/clawker/internal/text"
)

// BrowserFieldKind identifies how a field should be edited.
type BrowserFieldKind int

const (
	BrowserText        BrowserFieldKind = iota // Single-line text input
	BrowserBool                                // true/false select
	BrowserTriState                            // Deprecated: mapped to BrowserBool. Retained for iota stability.
	BrowserSelect                              // Bounded enum with Options
	BrowserInt                                 // Integer text input
	BrowserStringSlice                         // List editor (comma-separated)
	BrowserDuration                            // Duration text input
	BrowserMap                                 // Key-value map editor (default: KVEditorModel)
	BrowserStructSlice                         // Struct slice editor (default: YAML textarea)
)

// BrowserField represents a single field in the field browser.
type BrowserField struct {
	Path        string           // Dotted path used as key (e.g. "build.image")
	Label       string           // Human-readable label
	Description string           // Help text
	Kind        BrowserFieldKind // Widget type for editing
	Value       string           // Formatted current value (compact summary for browse display)
	EditValue   string           // Full value for editor pre-population (YAML for Map/StructSlice)
	Default     string           // Shown when Value is empty or "<unset>"
	Source      string           // Where this value came from (e.g. "~/.config/clawker/clawker.yaml")
	Options     []string         // For Select fields
	// Validator is called with the editor's Value() before confirming.
	// The string format depends on Kind: comma-separated for StringSlice,
	// YAML for Map/StructSlice, raw text for Text, Go literal for Int/Duration.
	Validator func(string) error
	Required  bool // Whether the field must have a value
	ReadOnly  bool // Whether the field is not editable
	Order     int  // Sort order (lower = first)

	// Editor is a custom editor factory. When non-nil, the field browser uses
	// it instead of the default kind-based dispatch. The returned value must
	// satisfy [FieldEditor]. Domain adapters provide this via overrides.
	Editor func(label, value string) any
}

// BrowserLayerTarget represents a save destination for a single field.
type BrowserLayerTarget struct {
	Label       string // "Original", "Local", "User"
	Description string // Shortened path for display
}

// BrowserResult holds the outcome of a field browser session.
type BrowserResult struct {
	Saved      bool // True if any field was persisted
	Cancelled  bool // True if the user cancelled
	SavedCount int  // Number of fields successfully saved
}

// BrowserLayer represents a discovered configuration layer with its raw data.
// Used to show per-layer value breakdowns for the selected field.
type BrowserLayer struct {
	Label string         // Human-readable label (e.g. "~/.config/clawker/clawker.yaml")
	Data  map[string]any // Raw YAML data from this layer
}

// BrowserConfig configures the field browser.
type BrowserConfig struct {
	Title        string               // Title displayed at the top
	Fields       []BrowserField       // Fields to display
	LayerTargets []BrowserLayerTarget // Per-field save destinations (Local, User, etc.)
	Layers       []BrowserLayer       // Discovered layers for per-field provenance display

	// OnFieldSaved is called when the user saves a single field to a layer.
	// fieldPath is the dotted path, value is the new string value,
	// targetIdx is the index into LayerTargets. Return error to show to user.
	OnFieldSaved func(fieldPath, value string, targetIdx int) error

	// OnFieldDeleted is called when the user deletes a field from a layer.
	// fieldPath is the dotted path, targetIdx is the index into LayerTargets.
	// Deletion removes the key from the target YAML file entirely, letting
	// lower-priority layers show through. Return error to show to user.
	OnFieldDeleted func(fieldPath string, targetIdx int) error

	// OnRefresh is called after a successful save or delete to get fresh
	// field values and layer data from the store. The TUI replaces its
	// displayed state with the returned data, ensuring the winning values
	// and layer breakdowns are always accurate. If nil, the field and
	// layer displays are not refreshed.
	OnRefresh func() (fields []BrowserField, layers []BrowserLayer)
}

// ---------------------------------------------------------------------------
// browserState
// ---------------------------------------------------------------------------

type browserState int

const (
	bsStateBrowse browserState = iota
	bsStateEdit
	bsStatePickLayer       // layer picker after field edit confirmation
	bsStatePickLayerDelete // layer picker for field deletion
)

// editKind identifies which sub-editor is active during bsStateEdit.
type editKind int

const (
	ekSelect   editKind = iota // SelectField (bool, tristate, enum)
	ekText                     // TextField (simple string, int, duration)
	ekList                     // ListEditorModel ([]string)
	ekTextarea                 // TextareaEditorModel (multiline string)
	ekKV                       // KVEditorModel (map[string]string)
	ekCustom                   // Custom FieldEditor from BrowserField.Editor factory
)

// ---------------------------------------------------------------------------
// tab grouping types
// ---------------------------------------------------------------------------

type browserRow struct {
	isHeading bool
	heading   string        // set when isHeading
	field     *BrowserField // set when !isHeading
	fieldIdx  int           // index into fields slice
}

type browserTab struct {
	name string
	rows []browserRow
}

// ---------------------------------------------------------------------------
// FieldBrowserModel — the BubbleTea model
// ---------------------------------------------------------------------------

var _ Model = (*FieldBrowserModel)(nil)

// FieldBrowserModel is a generic tabbed field browser/editor.
// It knows nothing about stores, reflection, or config schemas.
type FieldBrowserModel struct {
	title          string
	fields         []BrowserField
	layerTargets   []BrowserLayerTarget
	layers         []BrowserLayer
	onFieldSaved   func(fieldPath, value string, targetIdx int) error
	onFieldDeleted func(fieldPath string, targetIdx int) error
	onRefresh      func() ([]BrowserField, []BrowserLayer)
	savedCount     int
	state          browserState

	// Tab navigation
	tabs      []browserTab
	activeTab int
	activeRow int // index into current tab's rows (skips headings)
	scrollOff int // scroll offset for visible area

	// Edit state
	editIdx      int
	editKind     editKind
	textField    TextField
	selField     SelectField
	listEditor   ListEditorModel
	taEditor     TextareaEditorModel
	kvEditor     KVEditorModel
	customEditor FieldEditor // custom editor from BrowserField.Editor factory

	// Layer picker state (after edit confirmation)
	layerField    SelectField
	pendingPath   string // field path being saved
	pendingValue  string // value being saved
	lastSaveError string // error from OnFieldSaved, shown briefly

	// Result
	saved     bool // true if any field was persisted
	cancelled bool
	width     int
	height    int
}

// NewFieldBrowser creates a field browser from the given config.
func NewFieldBrowser(cfg BrowserConfig) *FieldBrowserModel {
	m := &FieldBrowserModel{
		title:          cfg.Title,
		fields:         cfg.Fields,
		layerTargets:   cfg.LayerTargets,
		layers:         cfg.Layers,
		onFieldSaved:   cfg.OnFieldSaved,
		onFieldDeleted: cfg.OnFieldDeleted,
		onRefresh:      cfg.OnRefresh,
		state:          bsStateBrowse,
		width:          80,
		height:         24,
	}
	m.tabs = m.buildTabs()
	if len(m.tabs) > 0 {
		m.activeRow = m.firstFieldRow(0)
	}
	return m
}

// Result returns the browser result after the program exits.
func (m *FieldBrowserModel) Result() BrowserResult {
	return BrowserResult{
		Saved:      m.saved,
		Cancelled:  m.cancelled,
		SavedCount: m.savedCount,
	}
}

// InBaseState returns true when the browser is in its root browse state
// (not editing, picking a layer, or confirming a delete). Callers embedding
// the browser as a wizard page use this to decide whether navigation keys
// (like Esc) should be handled by the parent or delegated to the browser.
func (m *FieldBrowserModel) InBaseState() bool {
	return m.state == bsStateBrowse
}

// ---------------------------------------------------------------------------
// Tab building
// ---------------------------------------------------------------------------

type fbFieldEntry struct {
	field    *BrowserField
	fieldIdx int
}

type fbSectionEntry struct {
	section string
	fields  []fbFieldEntry
}

// buildTabs groups fields into tabbed pages by top-level path key.
// Fields with 3+ path segments are grouped into sub-sections within the tab.
func (m *FieldBrowserModel) buildTabs() []browserTab {
	tabSections := make(map[string][]fbSectionEntry)
	sectionPos := make(map[string]map[string]int) // tab → section → slice index
	var tabOrder []string

	for i := range m.fields {
		f := &m.fields[i]
		parts := strings.SplitN(f.Path, ".", 3)
		tabName := parts[0]

		section := ""
		if len(parts) == 3 {
			section = parts[1]
		}

		if _, exists := sectionPos[tabName]; !exists {
			sectionPos[tabName] = make(map[string]int)
			tabOrder = append(tabOrder, tabName)
		}

		si, exists := sectionPos[tabName][section]
		if !exists {
			si = len(tabSections[tabName])
			sectionPos[tabName][section] = si
			tabSections[tabName] = append(tabSections[tabName], fbSectionEntry{section: section})
		}

		tabSections[tabName][si].fields = append(tabSections[tabName][si].fields, fbFieldEntry{field: f, fieldIdx: i})
	}

	tabs := make([]browserTab, 0, len(tabOrder))
	for _, tabName := range tabOrder {
		var rows []browserRow
		for _, sec := range tabSections[tabName] {
			if sec.section != "" {
				rows = append(rows, browserRow{isHeading: true, heading: fbFormatHeading(sec.section)})
			}
			for _, e := range sec.fields {
				rows = append(rows, browserRow{field: e.field, fieldIdx: e.fieldIdx})
			}
		}
		tabs = append(tabs, browserTab{name: fbFormatTabName(tabName), rows: rows})
	}

	return tabs
}

func (m *FieldBrowserModel) firstFieldRow(tabIdx int) int {
	if tabIdx >= len(m.tabs) {
		return 0
	}
	for i, r := range m.tabs[tabIdx].rows {
		if !r.isHeading {
			return i
		}
	}
	return 0
}

func (m *FieldBrowserModel) adjacentFieldRow(dir int) int {
	if m.activeTab >= len(m.tabs) {
		return 0
	}
	rows := m.tabs[m.activeTab].rows
	n := len(rows)
	for i := 1; i < n; i++ {
		idx := (m.activeRow + dir*i + n) % n
		if !rows[idx].isHeading {
			return idx
		}
	}
	return m.activeRow
}

func (m *FieldBrowserModel) nextFieldRow() int { return m.adjacentFieldRow(+1) }
func (m *FieldBrowserModel) prevFieldRow() int { return m.adjacentFieldRow(-1) }

// ---------------------------------------------------------------------------
// BubbleTea interface
// ---------------------------------------------------------------------------

func (m *FieldBrowserModel) Init() tea.Cmd {
	return nil
}

func (m *FieldBrowserModel) Update(msg tea.Msg) tea.Cmd {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.width = size.Width
		m.height = size.Height
		// Forward resize to active editor so it can adjust its dimensions.
		if m.state == bsStateEdit {
			return m.updateEdit(msg)
		}
		return nil
	}

	switch m.state {
	case bsStateBrowse:
		return m.updateBrowse(msg)
	case bsStateEdit:
		return m.updateEdit(msg)
	case bsStatePickLayer:
		return m.updatePickLayer(msg)
	case bsStatePickLayerDelete:
		return m.updatePickLayerDelete(msg)
	}
	return nil
}

func (m *FieldBrowserModel) updateBrowse(msg tea.Msg) tea.Cmd {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}

	switch {
	case IsQuit(key), IsEscape(key):
		m.cancelled = true
		return tea.Quit
	case IsEnter(key):
		if row, editable := m.editableRow(); editable {
			return m.enterEditState(row.fieldIdx)
		}
	case key.String() == "d":
		if row, editable := m.editableRow(); editable && m.onFieldDeleted != nil {
			return m.enterDeletePickLayer(row.field.Path)
		}
	case IsLeft(key):
		m.switchTab(-1)
	case IsRight(key), IsTab(key):
		m.switchTab(1)
	case IsDown(key):
		m.activeRow = m.nextFieldRow()
		m.ensureVisible()
	case IsUp(key):
		m.activeRow = m.prevFieldRow()
		m.ensureVisible()
	}
	return nil
}

// editableRow returns the selected row when it holds a field that can change.
func (m *FieldBrowserModel) editableRow() (browserRow, bool) {
	if m.activeTab >= len(m.tabs) {
		return browserRow{}, false
	}
	rows := m.tabs[m.activeTab].rows
	if m.activeRow >= len(rows) || rows[m.activeRow].isHeading || rows[m.activeRow].field.ReadOnly {
		return browserRow{}, false
	}
	return rows[m.activeRow], true
}

// switchTab moves delta tabs, wraps at the ends, and selects the first field.
func (m *FieldBrowserModel) switchTab(delta int) {
	if len(m.tabs) <= 1 {
		return
	}
	m.activeTab = (m.activeTab + delta + len(m.tabs)) % len(m.tabs)
	m.activeRow = m.firstFieldRow(m.activeTab)
	m.scrollOff = 0
}

func (m *FieldBrowserModel) enterEditState(idx int) tea.Cmd {
	m.state = bsStateEdit
	m.editIdx = idx
	f := m.fields[idx]

	// Custom editor takes priority over kind-based dispatch.
	if f.Editor != nil {
		editVal := f.EditValue
		if editVal == "" {
			editVal = f.Value
		}
		editor, ok := f.Editor(f.Label, editVal).(FieldEditor)
		if !ok {
			m.lastSaveError = fmt.Sprintf("field %q: editor factory did not return a FieldEditor", f.Path)
			m.state = bsStateBrowse
			return nil
		}
		m.editKind = ekCustom
		m.customEditor = editor
		if m.width > 0 && m.height > 0 {
			m.customEditor.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
		}
		return m.customEditor.Init()
	}

	currentVal := f.Value

	switch f.Kind {
	case BrowserBool, BrowserTriState:
		m.editKind = ekSelect
		options := []FieldOption{{Label: "true"}, {Label: "false"}}
		defaultIdx := 1
		if currentVal == "true" {
			defaultIdx = 0
		}
		m.selField = NewSelectField("edit", f.Label, options, defaultIdx)
		return nil

	case BrowserSelect:
		if len(f.Options) == 0 {
			m.state = bsStateBrowse
			return nil
		}
		m.editKind = ekSelect
		options := make([]FieldOption, len(f.Options))
		defaultIdx := 0
		for i, opt := range f.Options {
			options[i] = FieldOption{Label: opt}
			if opt == currentVal {
				defaultIdx = i
			}
		}
		m.selField = NewSelectField("edit", f.Label, options, defaultIdx)
		return nil

	case BrowserStringSlice:
		m.editKind = ekList
		var listOpts []ListEditorOption
		if f.Validator != nil {
			listOpts = append(listOpts, WithListValidator(f.Validator))
		}
		m.listEditor = NewListEditor(f.Label, currentVal, listOpts...)
		if m.width > 0 && m.height > 0 {
			m.listEditor, _ = m.listEditor.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
		}
		return m.listEditor.Init()

	case BrowserMap:
		editVal := f.EditValue
		if editVal == "" {
			editVal = currentVal
		}
		m.editKind = ekKV
		var kvOpts []KVEditorOption
		if f.Validator != nil {
			kvOpts = append(kvOpts, WithKVValidator(f.Validator))
		}
		m.kvEditor = NewKVEditor(f.Label, editVal, kvOpts...)
		if m.width > 0 && m.height > 0 {
			m.kvEditor, _ = m.kvEditor.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
		}
		return m.kvEditor.Init()

	case BrowserText, BrowserStructSlice:
		// Text and StructSlice both use the multiline textarea editor.
		// StructSlice prefers EditValue (full YAML); Text uses the display value.
		editVal := currentVal
		if f.Kind == BrowserStructSlice && f.EditValue != "" {
			editVal = f.EditValue
		}
		m.editKind = ekTextarea
		var taOpts []TextareaEditorOption
		if f.Validator != nil {
			taOpts = append(taOpts, WithTextareaValidator(f.Validator))
		}
		m.taEditor = NewTextareaEditor(f.Label, editVal, taOpts...)
		if m.width > 0 && m.height > 0 {
			m.taEditor, _ = m.taEditor.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
		}
		return m.taEditor.Init()

	default:
		// Int and Duration fields use single-line text input.
		m.editKind = ekText
		opts := []TextFieldOption{WithDefault(currentVal)}
		if f.Validator != nil {
			opts = append(opts, WithValidator(f.Validator))
		}
		m.textField = NewTextField("edit", f.Label, opts...)
		return m.textField.Init()
	}
}

func (m *FieldBrowserModel) updateEdit(msg tea.Msg) tea.Cmd {
	if m.editIdx < 0 || m.editIdx >= len(m.fields) {
		m.state = bsStateBrowse
		return nil
	}
	f := m.fields[m.editIdx]

	if m.browserCancelsEdit() && isEscapeKey(msg) {
		m.state = bsStateBrowse
		return nil
	}

	var cmd tea.Cmd
	switch m.editKind {
	case ekSelect:
		m.selField, cmd = m.selField.Update(msg)
		return m.finishValidated(f, m.selField.IsConfirmed(), false, m.selField.Value, fbFilterQuit(cmd))
	case ekText:
		m.textField, cmd = m.textField.Update(msg)
		return m.finishEdit(f, m.textField.IsConfirmed(), false, m.textField.Value, fbFilterQuit(cmd))
	case ekList:
		m.listEditor, cmd = m.listEditor.Update(msg)
		return m.finishEdit(f, m.listEditor.IsConfirmed(), m.listEditor.IsCancelled(), m.listEditor.Value, cmd)
	case ekTextarea:
		m.taEditor, cmd = m.taEditor.Update(msg)
		return m.finishEdit(f, m.taEditor.IsConfirmed(), false, m.taEditor.Value, cmd)
	case ekKV:
		m.kvEditor, cmd = m.kvEditor.Update(msg)
		return m.finishEdit(f, m.kvEditor.IsConfirmed(), m.kvEditor.IsCancelled(), m.kvEditor.Value, cmd)
	case ekCustom:
		cmd = m.customEditor.Update(msg)
		ed := m.customEditor
		return m.finishValidated(f, ed.IsConfirmed(), ed.IsCancelled(), ed.Value, cmd)
	}

	return nil
}

// browserCancelsEdit reports whether the browser handles Esc for the active
// editor. The select, text and textarea editors get no Esc. For the textarea
// this also prevents accidental cancellation from fragmented arrow-key escape
// sequences (e.g. holding left arrow generates rapid ESC [ D; read boundaries
// can split ESC from [D, delivering a standalone Esc).
func (m *FieldBrowserModel) browserCancelsEdit() bool {
	return m.editKind == ekSelect || m.editKind == ekText || m.editKind == ekTextarea
}

// finishEdit moves on after an editor update: to the layer picker when the
// editor confirmed, back to browse when it cancelled, else it returns cmd.
// It calls value only on confirmation: map and list editors serialize there.
func (m *FieldBrowserModel) finishEdit(
	f BrowserField, confirmed, cancelled bool, value func() string, cmd tea.Cmd,
) tea.Cmd {
	switch {
	case confirmed:
		return m.enterPickLayer(f.Path, value())
	case cancelled:
		m.state = bsStateBrowse
		return nil
	}
	return cmd
}

// finishValidated is finishEdit for the editors without their own validator
// (select, custom): it reads a confirmed value once and runs the field's
// Validator on it before the layer picker.
func (m *FieldBrowserModel) finishValidated(
	f BrowserField, confirmed, cancelled bool, value func() string, cmd tea.Cmd,
) tea.Cmd {
	if !confirmed {
		return m.finishEdit(f, false, cancelled, value, cmd)
	}
	v := value()
	if m.validateBeforeSave(f, v) != nil {
		return nil
	}
	return m.finishEdit(f, true, cancelled, func() string { return v }, cmd)
}

// isEscapeKey reports whether msg is a press of the escape key.
func isEscapeKey(msg tea.Msg) bool {
	key, ok := msg.(tea.KeyPressMsg)
	return ok && IsEscape(key)
}

// validateBeforeSave runs the field's Validator (if any) and stores the error
// on lastSaveError, returning to browse state. Used for editor types that
// don't have built-in validator support (ekSelect, ekCustom).
func (m *FieldBrowserModel) validateBeforeSave(f BrowserField, value string) error {
	if f.Validator == nil {
		return nil
	}
	if err := f.Validator(value); err != nil {
		m.lastSaveError = err.Error()
		m.state = bsStateBrowse
		return err
	}
	return nil
}

// enterPickLayer transitions to the layer picker after a field edit is confirmed.
func (m *FieldBrowserModel) enterPickLayer(fieldPath, value string) tea.Cmd {
	if len(m.layerTargets) == 0 {
		m.lastSaveError = "no save destinations available"
		m.state = bsStateBrowse
		return nil
	}

	m.pendingPath = fieldPath
	m.pendingValue = value
	m.state = bsStatePickLayer

	options := make([]FieldOption, len(m.layerTargets))
	for i, t := range m.layerTargets {
		options[i] = FieldOption{Label: t.Label, Description: t.Description}
	}
	m.layerField = NewSelectField("layer", "Save to:", options, 0)
	return nil
}

func (m *FieldBrowserModel) updatePickLayer(msg tea.Msg) tea.Cmd {
	if isEscapeKey(msg) {
		// Discard the edit, return to browse.
		m.pendingPath = ""
		m.pendingValue = ""
		m.state = bsStateBrowse
		return nil
	}

	var cmd tea.Cmd
	m.layerField, cmd = m.layerField.Update(msg)
	if !m.layerField.IsConfirmed() {
		return fbFilterQuit(cmd)
	}

	// Persist via callback.
	idx := m.layerField.SelectedIndex()
	switch {
	case m.onFieldSaved == nil:
		m.failPending("save not available (no save handler configured)")
	case idx < 0 || idx >= len(m.layerTargets):
		m.commitPending()
	default:
		if err := m.onFieldSaved(m.pendingPath, m.pendingValue, idx); err != nil {
			m.failPending(err.Error())
			return nil
		}
		m.commitPending()
	}
	return nil
}

// failPending shows a save or delete error and returns to browse.
func (m *FieldBrowserModel) failPending(message string) {
	m.lastSaveError = message
	m.state = bsStateBrowse
}

// commitPending records a successful save or delete of the pending field
// (a delete has an empty pending value) and returns to browse.
func (m *FieldBrowserModel) commitPending() {
	if !m.refresh() {
		// No refresh callback — update field value directly.
		for i := range m.fields {
			if m.fields[i].Path == m.pendingPath {
				m.fields[i].Value = m.pendingValue
				break
			}
		}
	}
	m.lastSaveError = "" // Clear any previous error on success.
	m.saved = true
	m.savedCount++
	m.pendingPath = ""
	m.pendingValue = ""
	m.state = bsStateBrowse
}

// enterDeletePickLayer transitions to the layer picker for deleting a field.
func (m *FieldBrowserModel) enterDeletePickLayer(fieldPath string) tea.Cmd {
	if len(m.layerTargets) == 0 {
		m.lastSaveError = "no save destinations available"
		m.state = bsStateBrowse
		return nil
	}

	m.pendingPath = fieldPath
	m.pendingValue = ""
	m.state = bsStatePickLayerDelete

	options := make([]FieldOption, len(m.layerTargets))
	for i, t := range m.layerTargets {
		options[i] = FieldOption{Label: t.Label, Description: t.Description}
	}
	m.layerField = NewSelectField("layer", "Delete from:", options, 0)
	return nil
}

func (m *FieldBrowserModel) updatePickLayerDelete(msg tea.Msg) tea.Cmd {
	if isEscapeKey(msg) {
		m.pendingPath = ""
		m.state = bsStateBrowse
		return nil
	}

	var cmd tea.Cmd
	m.layerField, cmd = m.layerField.Update(msg)
	if !m.layerField.IsConfirmed() {
		return fbFilterQuit(cmd)
	}

	idx := m.layerField.SelectedIndex()
	switch {
	case m.onFieldDeleted == nil:
		m.failPending("delete not available (no delete handler configured)")
	case idx < 0 || idx >= len(m.layerTargets):
		m.commitPending()
	default:
		if err := m.onFieldDeleted(m.pendingPath, idx); err != nil {
			m.failPending(err.Error())
			return nil
		}
		m.commitPending()
	}
	return nil
}

// ---------------------------------------------------------------------------
// State refresh
// ---------------------------------------------------------------------------

// refresh replaces fields and layers with fresh data from the OnRefresh
// callback, then rebuilds tabs while preserving the cursor position.
// Called after every successful save or delete so that winning values
// and layer breakdowns reflect the current store state.
// Returns true if the refresh was performed, false if no callback is set.
func (m *FieldBrowserModel) refresh() bool {
	if m.onRefresh == nil {
		return false
	}
	fields, layers := m.onRefresh()
	m.fields = fields
	m.layers = layers

	// Rebuild tabs from fresh fields, preserving cursor position.
	prevTab := m.activeTab
	prevRow := m.activeRow
	m.tabs = m.buildTabs()
	if prevTab < len(m.tabs) {
		m.activeTab = prevTab
		// Clamp row to tab bounds.
		if prevRow < len(m.tabs[prevTab].rows) {
			m.activeRow = prevRow
		} else {
			m.activeRow = m.firstFieldRow(prevTab)
		}
	} else if len(m.tabs) > 0 {
		m.activeTab = 0
		m.activeRow = m.firstFieldRow(0)
	}
	return true
}

// ---------------------------------------------------------------------------
// Scroll
// ---------------------------------------------------------------------------

func (m *FieldBrowserModel) ensureVisible() {
	// Iterate to convergence: visibleRows() depends on scrollOff (variable-height
	// rows mean the count changes with the starting position). Three iterations
	// is sufficient — each adjustment moves scrollOff closer to activeRow.
	for range 3 {
		visible := m.visibleRows()
		if visible <= 0 {
			return
		}
		if m.activeRow < m.scrollOff {
			m.scrollOff = m.activeRow
		} else if m.activeRow >= m.scrollOff+visible {
			m.scrollOff = max(m.activeRow-visible+1, 0)
		} else {
			return // active row is visible
		}
	}
}

// visibleLines returns the number of terminal lines available for the field list.
func (m *FieldBrowserModel) visibleLines() int {
	// Chrome: title(2) + tabbar(2) + status/help(3: newline + optional error + help bar).
	chrome := 7
	if len(m.layers) > 0 {
		chrome += len(m.layers) + 2 // divider + entries
	}
	return max(m.height-chrome, 5)
}

// rowLines returns the number of terminal lines a row consumes.
func rowLines(row browserRow) int {
	if row.isHeading {
		return 1
	}
	if row.field != nil && row.field.Description != "" {
		return 2 // label+value line + description line
	}
	return 1
}

// visibleRows returns how many rows fit from scrollOff within the available lines.
func (m *FieldBrowserModel) visibleRows() int {
	lines := m.visibleLines()
	if m.activeTab >= len(m.tabs) {
		return max(lines, 3)
	}
	rows := m.tabs[m.activeTab].rows
	count := 0
	used := 0
	for i := m.scrollOff; i < len(rows); i++ {
		rl := rowLines(rows[i])
		if used+rl > lines {
			break
		}
		used += rl
		count++
	}
	if count < 3 {
		return 3
	}
	return count
}

// ---------------------------------------------------------------------------
// View
// ---------------------------------------------------------------------------

func (m *FieldBrowserModel) View() string {
	var b strings.Builder

	// Title
	b.WriteString("  ")
	b.WriteString(iostreams.TitleStyle.Render(m.title))
	b.WriteString("\n\n")

	switch m.state {
	case bsStateBrowse:
		m.viewBrowse(&b)
	case bsStateEdit:
		m.viewEdit(&b)
	case bsStatePickLayer, bsStatePickLayerDelete:
		b.WriteString(m.layerField.View())
	}

	return b.String()
}

func (m *FieldBrowserModel) viewBrowse(b *strings.Builder) {
	// Tab bar
	m.renderTabBar(b)
	b.WriteString("\n")

	// Field list for active tab
	if m.activeTab < len(m.tabs) {
		tab := m.tabs[m.activeTab]
		visible := m.visibleRows()
		end := min(m.scrollOff+visible, len(tab.rows))

		for i := m.scrollOff; i < end; i++ {
			row := tab.rows[i]
			if row.isHeading {
				b.WriteString("  ")
				w := m.width - 4
				if w < 10 {
					w = 40
				}
				b.WriteString(RenderLeftLabeledDivider(row.heading, w))
				b.WriteString("\n")
				continue
			}

			selected := i == m.activeRow
			m.renderFieldRow(b, row, selected)
			b.WriteString("\n")
		}

		// Scroll indicator (count only field rows, not section headings)
		if len(tab.rows) > visible {
			fieldIdx, fieldTotal := 0, 0
			for i, r := range tab.rows {
				if !r.isHeading {
					fieldTotal++
					if i <= m.activeRow {
						fieldIdx++
					}
				}
			}
			b.WriteString("  ")
			b.WriteString(iostreams.MutedStyle.Render(
				fmt.Sprintf("[%d/%d]", fieldIdx, fieldTotal)))
			b.WriteString("\n")
		}
	}

	// Layer breakdown for selected field
	if len(m.layers) > 0 && m.activeTab < len(m.tabs) {
		rows := m.tabs[m.activeTab].rows
		if m.activeRow < len(rows) && !rows[m.activeRow].isHeading {
			m.renderLayerBreakdown(b, rows[m.activeRow].field)
		}
	}

	// Status line
	b.WriteString("\n")
	if m.lastSaveError != "" {
		b.WriteString("  ")
		b.WriteString(iostreams.ErrorStyle.Render("Error: " + m.lastSaveError))
		b.WriteString("\n")
	}

	// Help bar
	b.WriteString("  ")
	b.WriteString(iostreams.HelpKeyStyle.Render("←/→"))
	b.WriteString(iostreams.HelpDescStyle.Render(" tab"))
	b.WriteString("  ")
	b.WriteString(iostreams.HelpKeyStyle.Render("↑/↓"))
	b.WriteString(iostreams.HelpDescStyle.Render(" navigate"))
	b.WriteString("  ")
	b.WriteString(iostreams.HelpKeyStyle.Render("enter"))
	b.WriteString(iostreams.HelpDescStyle.Render(" edit"))
	if m.onFieldDeleted != nil {
		b.WriteString("  ")
		b.WriteString(iostreams.HelpKeyStyle.Render("d"))
		b.WriteString(iostreams.HelpDescStyle.Render(" delete"))
	}
	b.WriteString("  ")
	b.WriteString(iostreams.HelpKeyStyle.Render("esc"))
	b.WriteString(iostreams.HelpDescStyle.Render(" quit"))
}

func (m *FieldBrowserModel) renderTabBar(b *strings.Builder) {
	b.WriteString("  ")
	for i, tab := range m.tabs {
		if i > 0 {
			b.WriteString(iostreams.MutedStyle.Render(" │ "))
		}
		label := tab.name
		if i == m.activeTab {
			b.WriteString(iostreams.ListItemSelectedStyle.Render(label))
		} else {
			b.WriteString(iostreams.MutedStyle.Render(label))
		}
	}
	b.WriteString("\n")
}

func (m *FieldBrowserModel) renderFieldRow(b *strings.Builder, row browserRow, selected bool) {
	f := row.field
	label := f.Label
	value := f.Value
	// Show effective default when value is unset.
	if (value == "<unset>" || value == "") && f.Default != "" {
		value = f.Default + " (default)"
	}
	if f.ReadOnly {
		label = label + " (read-only)"
	}

	// Pad label to fixed width for alignment.
	maxLabel := 30
	if m.width > 60 {
		maxLabel = m.width / 3
	}
	paddedLabel := text.PadRight(label, maxLabel)

	if selected {
		b.WriteString("  > ")
		b.WriteString(iostreams.ListItemSelectedStyle.Render(paddedLabel))
	} else {
		b.WriteString("    ")
		b.WriteString(paddedLabel)
	}
	// Truncate long values to fit the terminal width.
	maxVal := m.width - maxLabel - 8
	if maxVal < 10 {
		maxVal = 40
	}
	displayVal := value
	if strings.Contains(displayVal, "\n") {
		displayVal = strings.SplitN(displayVal, "\n", 2)[0] + "..."
	}
	displayVal = text.Truncate(displayVal, maxVal)

	b.WriteString("  ")
	if f.ReadOnly {
		b.WriteString(iostreams.MutedStyle.Render(displayVal))
	} else {
		b.WriteString(displayVal)
	}

	// Show source provenance when selected.
	if selected && f.Source != "" {
		b.WriteString("  ")
		b.WriteString(iostreams.MutedStyle.Render("← " + f.Source))
	}

	// Show description below the field.
	if f.Description != "" {
		b.WriteString("\n")
		b.WriteString("    ")
		desc := f.Description
		maxDesc := m.width - 8
		if maxDesc < 10 {
			maxDesc = 10
		}
		desc = text.Truncate(desc, maxDesc)
		b.WriteString(iostreams.MutedStyle.Render(desc))
	}
}

// renderLayerBreakdown shows what each layer has for the given field.
// Walks the field's dotted path through each layer's raw data map.
func (m *FieldBrowserModel) renderLayerBreakdown(b *strings.Builder, f *BrowserField) {
	segments := strings.Split(f.Path, ".")

	type layerValue struct {
		label string
		value string
	}
	var entries []layerValue

	for _, layer := range m.layers {
		val, found := lookupMapPath(layer.Data, segments)
		if !found {
			continue
		}
		if val == "" {
			val = `""`
		}
		entries = append(entries, layerValue{label: layer.Label, value: val})
	}

	if len(entries) == 0 {
		return
	}

	b.WriteString("\n")
	w := m.width - 4
	if w < 10 {
		w = 40
	}
	b.WriteString("  ")
	b.WriteString(RenderLabeledDivider("layers", w))
	b.WriteString("\n")

	// Find max label width for alignment.
	maxLabel := 0
	for _, e := range entries {
		if len(e.label) > maxLabel {
			maxLabel = len(e.label)
		}
	}

	for i, e := range entries {
		isWinner := i == 0 // first layer with a value = highest priority = winner
		b.WriteString("    ")
		label := text.PadRight(e.label, maxLabel)
		if isWinner {
			b.WriteString(iostreams.ListItemSelectedStyle.Render(label))
			b.WriteString("  ")
			b.WriteString(e.value)
		} else {
			b.WriteString(iostreams.MutedStyle.Render(label))
			b.WriteString("  ")
			b.WriteString(iostreams.MutedStyle.Render(e.value))
		}
		b.WriteString("\n")
	}
}

// lookupMapPath walks a dotted path through nested map[string]any.
// Returns the formatted value at the leaf and whether the path was found.
// A found path with an empty-string or nil value still returns found=true
// so callers can distinguish "key absent" from "key present but empty".
func lookupMapPath(data map[string]any, segments []string) (string, bool) {
	current := any(data)
	for _, seg := range segments {
		m, ok := current.(map[string]any)
		if !ok {
			return "", false
		}
		current, ok = m[seg]
		if !ok {
			return "", false
		}
	}
	if current == nil {
		return "", true
	}
	return fmt.Sprintf("%v", current), true
}

func (m *FieldBrowserModel) viewEdit(b *strings.Builder) {
	if m.editIdx < 0 || m.editIdx >= len(m.fields) {
		return
	}
	switch m.editKind {
	case ekSelect:
		b.WriteString(m.selField.View())
	case ekText:
		b.WriteString(m.textField.View())
	case ekList:
		b.WriteString(m.listEditor.View())
	case ekTextarea:
		b.WriteString(m.taEditor.View())
	case ekKV:
		b.WriteString(m.kvEditor.View())
	case ekCustom:
		if m.customEditor != nil {
			b.WriteString(m.customEditor.View())
		}
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// fbFormatTabName formats a yaml key for tab display (e.g. "host_proxy" → "Host Proxy").
func fbFormatTabName(key string) string {
	return fbFormatHeading(key)
}

// fbFormatHeading turns a yaml key like "git_credentials" into "Git Credentials".
func fbFormatHeading(key string) string {
	parts := strings.Split(key, "_")
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

// fbFilterQuit filters out tea.Quit commands from child widgets to prevent
// them from terminating the parent browser.
func fbFilterQuit(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		msg := cmd()
		if _, ok := msg.(tea.QuitMsg); ok {
			return nil
		}
		return msg
	}
}
