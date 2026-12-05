package sight

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Plugin adds a coherent feature to a panel: resources, pages, dashboard
// widgets, and nav groups, under one ID.
type Plugin interface {
	// PluginID names the plugin, [a-z][a-z0-9-]*, unique per panel.
	PluginID() string
	// Install declares the plugin's definitions through in. It does no I/O.
	Install(in *Installer) error
}

// Installer is what a Plugin receives in Install. It declares definitions
// only: it exposes none of the panel's services (database, audit, queue,
// storage), and everything it registers is checked by the panel's policy
// like anything else, so a plugin gains no privileges.
type Installer struct {
	p    *Panel
	id   string
	errs []error
}

// Register adds resources and custom pages, as Panel.Register does.
func (in *Installer) Register(items ...Registrable) error {
	err := in.p.Register(items...)
	if err != nil {
		in.errs = append(in.errs, err)
	}
	return err
}

// Dashboard places widgets on the panel's overview, after those already there.
func (in *Installer) Dashboard(ms ...*Metric) {
	in.p.mu.Lock()
	defer in.p.mu.Unlock()
	for _, m := range ms {
		if m == nil {
			in.errs = append(in.errs, errors.New("Dashboard: nil metric"))
			continue
		}
		in.errs = append(in.errs, m.errs...)
		in.p.widgets = append(in.p.widgets, m)
	}
}

// Nav declares sidebar groups, as WithNav does.
func (in *Installer) Nav(groups ...NavGroup) {
	in.p.mu.Lock()
	defer in.p.mu.Unlock()
	in.p.groups = append(in.p.groups, groups...)
}

// Stylesheet loads href after the panel's own stylesheets. href must be a
// same-origin absolute path such as /static/plugin.css; the panel does not
// serve it.
func (in *Installer) Stylesheet(href string) {
	if err := checkStylesheet(href); err != nil {
		in.errs = append(in.errs, err)
		return
	}
	in.p.mu.Lock()
	defer in.p.mu.Unlock()
	if !slices.Contains(in.p.theme.Stylesheets, href) {
		in.p.theme.Stylesheets = append(slices.Clone(in.p.theme.Stylesheets), href)
	}
}

func checkStylesheet(href string) error {
	if !strings.HasPrefix(href, "/") || strings.HasPrefix(href, "//") || strings.ContainsAny(href, "\"'<> \\") {
		return fmt.Errorf("stylesheet %q must be a same-origin path", href)
	}
	return nil
}

// WithPlugins installs ps at the end of New, in order. Their errors are
// reported with the panel's other definition errors.
func WithPlugins(ps ...Plugin) PanelOption {
	return func(p *Panel) { p.pendingPlugins = append(p.pendingPlugins, ps...) }
}

// Use installs plugins, in order. It returns every error at once, and a
// plugin whose Install fails leaves nothing behind. Like Register it fails
// once the panel started serving.
func (p *Panel) Use(ps ...Plugin) error {
	p.useMu.Lock()
	defer p.useMu.Unlock()
	var errs []error
	for _, pl := range ps {
		if err := p.install(pl); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Plugins lists the installed plugin IDs in installation order.
func (p *Panel) Plugins() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.pluginIDs)
}

type panelSnapshot struct {
	resources []resourceRT
	bySlug    map[string]resourceRT
	pages     []*pageDef
	widgets   []*Metric
	groups    []NavGroup
	styles    []string
}

func (p *Panel) snapshot() panelSnapshot {
	return panelSnapshot{
		resources: slices.Clone(p.resources),
		bySlug:    cloneMap(p.bySlug),
		pages:     slices.Clone(p.pages),
		widgets:   slices.Clone(p.widgets),
		groups:    slices.Clone(p.groups),
		styles:    slices.Clone(p.theme.Stylesheets),
	}
}

func (p *Panel) restore(s panelSnapshot) {
	p.resources, p.bySlug, p.pages, p.widgets, p.groups = s.resources, s.bySlug, s.pages, s.widgets, s.groups
	p.theme.Stylesheets = s.styles
}

func cloneMap[K comparable, V any](m map[K]V) map[K]V {
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (p *Panel) install(pl Plugin) (err error) {
	if pl == nil {
		return fmt.Errorf("sight: panel %q: nil plugin", p.id)
	}
	id := pl.PluginID()
	if !panelIDRE.MatchString(id) {
		return fmt.Errorf("sight: panel %q: plugin id %q must match [a-z][a-z0-9-]*", p.id, id)
	}
	p.mu.Lock()
	if p.handler != nil {
		p.mu.Unlock()
		return fmt.Errorf("sight: Use after the panel started serving (plugin %q)", id)
	}
	if slices.Contains(p.pluginIDs, id) {
		p.mu.Unlock()
		return fmt.Errorf("sight: panel %q: plugin %q is installed twice", p.id, id)
	}
	snap := p.snapshot()
	p.mu.Unlock()

	in := &Installer{p: p, id: id}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
		if err == nil {
			err = errors.Join(in.errs...)
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if err != nil {
			p.restore(snap)
			err = fmt.Errorf("sight: panel %q: plugin %q: %w", p.id, id, err)
			return
		}
		p.pluginIDs = append(p.pluginIDs, id)
	}()
	return pl.Install(in)
}

func (p *Panel) installPending() {
	ps := p.pendingPlugins
	p.pendingPlugins = nil
	if err := p.Use(ps...); err != nil {
		p.defErrs = append(p.defErrs, err)
	}
}
