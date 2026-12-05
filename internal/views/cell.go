package views

import "github.com/fletchhq/fletch/crest"

// CellView renders one Cell.
type CellView struct {
	C Cell
}

// Prose renders trusted HTML from the panel's Markdown renderer.
type Prose struct {
	// Crest binds the template prop html to this field by capitalizing its
	// first letter, so it cannot be spelled HTML.
	Html crest.Component //nolint:staticcheck // ST1003: see above
}

// WidgetSlot renders the control of a field widget.
type WidgetSlot struct {
	C crest.Component
}

// FieldInput renders one form input, or a read-only value.
type FieldInput struct {
	F FormField
}

// ReadValue renders a read-only field's value.
type ReadValue struct {
	F FormField
}

// FieldActionButton renders the action a field carries beside its value.
type FieldActionButton struct {
	A ActionButton
}

// AsideRow renders a read-only field of an aside section as a label and
// value row.
type AsideRow struct {
	F FormField
}

// SectionCard renders a section of a form or a detail page.
type SectionCard struct {
	S FormSection
}

// ComboBox renders a searchable picker.
type ComboBox struct {
	C  Combo
	ID string
}

// BelongsOne renders a single-value BelongsTo picker: the chosen record
// with Clear, which opens into a search box over a list of matches.
type BelongsOne struct {
	C  Combo
	ID string
}

// DropZone renders a File or Image uploader.
type DropZone struct {
	F FormField
}

// DataTable renders the table of an index or a relation manager. Ev is the
// event prefix, "index" or "rel".
type DataTable struct {
	D      IndexData
	Ev     string
	Detach bool
}

// RelationManager renders a record's relation managers.
type RelationManager struct {
	R RelationView
}

// FilterBar renders an index's lenses, filters, saved views, and columns.
type FilterBar struct {
	D IndexData
}

// ActionDialog renders an action's dialog.
type ActionDialog struct {
	M ActionModal
}

// RunTray renders the runs a view watches.
type RunTray struct {
	Runs []RunItem
}
