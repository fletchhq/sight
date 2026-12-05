// Package sight builds back-office panels from typed Go definitions: an
// index, a detail view, and create and edit forms for each resource, served
// as Crest + Live pages under a strict CSP.
//
// A panel is defined with New, given resources with Register, and served
// with fletch.MountAdmin, Mount, or Routes. Resources read and write through
// a NockRepo or any Repository; every request and Live event is checked
// against the panel's rbac policy, and every write is audited. A Plugin adds
// a whole feature to a panel. See docs/sight.md and docs/plugins.md.
package sight
