package sight

import (
	"context"
	"errors"
	"strings"

	"github.com/fletchhq/fletch/audit"
	"github.com/fletchhq/fletch/nock"
	"github.com/fletchhq/sight/internal/views"
)

type detailResult struct {
	data  views.Detail
	title string
}

// detail shows the row with rawID; with withTrashed, the row may also be
// in the trash, and then shows only the trash actions.
func (rt *resRT[T, ID]) detail(ctx context.Context, rawID string, withTrashed bool) (detailResult, error) {
	if err := rt.p.require(ctx, rt.perm("view"), nil); err != nil {
		return detailResult{}, err
	}
	scope := nock.ActiveOnly
	if withTrashed {
		scope = nock.WithTrashed
	}
	id, row, trashed, err := rt.findIn(ctx, rawID, scope)
	if err != nil {
		return detailResult{}, err
	}
	if err := rt.p.require(ctx, rt.perm("view"), row); err != nil {
		return detailResult{}, err
	}
	m := &rt.m
	d := views.Detail{
		Title:     rt.r.title(row),
		Singular:  strings.ToLower(m.singular),
		BackHref:  rt.basePath(),
		BackLabel: m.plural,
	}
	if rt.r.subtitle != nil {
		d.Subtitle = rt.r.subtitle(row)
	}
	if trashed {
		d.Subtitle = strings.TrimPrefix(d.Subtitle+" · In the trash", " · ")
	}
	inline, inlineOrder, rest := rt.rowActions(ctx, id, row, trashed)
	d.Actions = rest
	env := rt.env(true)
	fields := map[string]views.FormField{}
	for _, f := range rt.r.fields {
		fm := f.meta()
		if !fm.onDetail || !rt.canSee(ctx, f) {
			continue
		}
		ff := views.FormField{
			Name: fm.name, ID: "d-" + fm.name, Label: fm.displayLabel(), Kind: fm.kind, ReadOnly: true,
			Wide: fm.fullWidth(), Narrow: fm.span == 1, Action: inline[fm.name],
		}
		ff.Display, ff.Empty = readDisplay(f.cell(ctx, env, row))
		if ff.Empty && fm.hideEmpty {
			continue
		}
		fields[fm.name] = ff
	}
	d.Sections, d.Aside = rt.sectioned(fields, false)
	d.Actions = append(d.Actions, unshown(inline, inlineOrder, fields)...)
	if rt.writer != nil && !trashed {
		if rt.p.require(ctx, rt.perm("update"), row) == nil {
			d.EditURL = rt.rowPath(id) + "/edit"
		}
		if rt.p.require(ctx, rt.perm("delete"), row) == nil {
			d.DeleteURL = rt.rowPath(id) + "/delete"
		}
	}
	for _, pg := range m.pages {
		if !trashed && (pg.meta.can == "" || rt.p.can(ctx, pg.meta.can)) {
			d.Pages = append(d.Pages, views.Crumb{Label: pg.title, Href: rt.rowPath(id) + "/" + pg.slug})
		}
	}
	return detailResult{data: d, title: d.Title}, nil
}

// rowActions returns the row actions offered on row: the ones a field
// carries, by field name in action order, and the rest.
func (rt *resRT[T, ID]) rowActions(ctx context.Context, id ID, row *T, trashed bool) (inline map[string]views.ActionButton, order []string, rest []views.ActionButton) {
	inline = map[string]views.ActionButton{}
	for _, a := range rt.actions {
		am := a.actionMeta()
		if am.mode&modeRow == 0 || !offeredOn(am, trashed) || rt.p.require(ctx, am.perm(rt.m.kind), row) != nil || !a.available(ctx, row) {
			continue
		}
		b := views.ActionButton{Label: am.label, Key: am.key, Resource: rt.m.slug, Row: rt.formatID(id), Destructive: am.destructive}
		if field, ok := rt.fieldActions[am.key]; ok {
			inline[field] = b
			order = append(order, field)
			continue
		}
		rest = append(rest, b)
	}
	return inline, order, rest
}

// unshown returns the field actions whose field is not on the page, so
// they are offered with the page's actions instead.
func unshown(inline map[string]views.ActionButton, order []string, fields map[string]views.FormField) []views.ActionButton {
	var out []views.ActionButton
	for _, field := range order {
		if _, shown := fields[field]; !shown {
			out = append(out, inline[field])
		}
	}
	return out
}

// errStillReferenced means a delete hit a foreign key.
var errStillReferenced = errors.New("sight: the record is still referenced")

func (rt *resRT[T, ID]) deleteRow(ctx context.Context, rawID string) error {
	p, kind := rt.p, rt.m.kind
	ev := audit.Event{Action: "admin." + kind + ".delete", Resource: kind + "/" + rawID, Metadata: map[string]any{"panel": p.id}}
	if rt.writer == nil {
		return ErrNotFound
	}
	if err := p.require(ctx, rt.perm("delete"), nil); err != nil {
		p.recordDenied(ctx, ev)
		return err
	}
	id, row, err := rt.find(ctx, rawID)
	if err != nil {
		return err
	}
	ev.Resource = kind + "/" + rt.formatID(id)
	if err := p.require(ctx, rt.perm("delete"), row); err != nil {
		p.recordDenied(ctx, ev)
		return err
	}
	ev.Outcome = audit.Success
	err = p.mutate(ctx, &ev, func(ctx context.Context) error { return rt.writer.Delete(ctx, id) })
	if errors.Is(err, nock.ErrForeignKey) {
		return errStillReferenced
	}
	return err
}
