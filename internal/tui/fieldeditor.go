package tui

// FieldEditor is the contract for custom field editors plugged into
// [FieldBrowserModel] via the [BrowserField.Editor] factory.
//
// Update changes the receiver. The built-in editors have value semantics;
// [NewFieldEditor] wraps one of them as a FieldEditor. Domain adapters can
// implement their own editors as well.
type FieldEditor interface {
	Model
	Value() string     // Edited value as a string (YAML for complex types).
	IsConfirmed() bool // True when the user accepted the edit.
	IsCancelled() bool // True when the user cancelled the edit.
	Err() string       // Current validation error message, or "" if none.
}

// valueEditor is an editor with value semantics, such as [KVEditorModel].
type valueEditor[M any] interface {
	valueModel[M]
	Value() string
	IsConfirmed() bool
	IsCancelled() bool
	Err() string
}

// ValueEditor holds a value-semantics editor behind the [FieldEditor] contract.
type ValueEditor[M valueEditor[M]] struct {
	boxed[M]
}

// NewFieldEditor wraps a built-in editor, for use in a [BrowserField.Editor] factory.
func NewFieldEditor[M valueEditor[M]](editor M) *ValueEditor[M] {
	// model is promoted from boxed[M]; Go 1.27 allows a promoted field as a
	// literal key, and the modernize embedlit check requires this form.
	return &ValueEditor[M]{model: editor}
}

// Value returns the edited value.
func (e *ValueEditor[M]) Value() string { return e.model.Value() }

// IsConfirmed reports whether the user accepted the edit.
func (e *ValueEditor[M]) IsConfirmed() bool { return e.model.IsConfirmed() }

// IsCancelled reports whether the user cancelled the edit.
func (e *ValueEditor[M]) IsCancelled() bool { return e.model.IsCancelled() }

// Err returns the current validation error message.
func (e *ValueEditor[M]) Err() string { return e.model.Err() }

// Compile-time checks: the map and item list editors wrap as FieldEditor.
var (
	_ FieldEditor = (*ValueEditor[KVEditorModel])(nil)
	_ FieldEditor = (*ValueEditor[ItemListEditorModel])(nil)
)

// StructFieldDef describes a single field within a struct, used by
// [FormEditorModel] and [ItemListEditorModel] to display and edit
// struct members without domain knowledge.
type StructFieldDef struct {
	Key   string // YAML key (e.g. "cmd", "alpine")
	Label string // Human-readable label (e.g. "Command", "Alpine")
}
