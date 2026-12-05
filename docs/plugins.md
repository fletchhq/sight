# Plugins

A plugin adds one coherent feature to a panel under one ID: resources, custom pages, dashboard widgets, nav groups, and a stylesheet. An audit log viewer, a billing section, or a support inbox each fit in one plugin that other panels can install.

```go
type Plugin interface {
	PluginID() string            // [a-z][a-z0-9-]*, unique per panel
	Install(in *Installer) error // definitions only, no I/O
}
```

## Writing a plugin

```go
type Reports struct{}

func (Reports) PluginID() string { return "reports" }

func (Reports) Install(in *sight.Installer) error {
	in.Nav(sight.Group("Reports", "file-text"))
	in.Dashboard(sight.ValueMetric("revenue", "Revenue", revenue).Can("report:revenue"))
	in.Stylesheet("/static/reports.css")
	return in.Register(
		sight.CustomPage("weekly", "Weekly", newWeekly, sight.InGroup("Reports"), sight.Can("report:view")),
	)
}
```

`*sight.Installer` has four methods:

| Method | Does |
|---|---|
| `Register(items ...Registrable) error` | Adds resources and custom pages, as `Panel.Register` does. |
| `Dashboard(ms ...*Metric)` | Appends widgets to the overview. |
| `Nav(groups ...NavGroup)` | Declares sidebar groups, as `WithNav` does. |
| `Stylesheet(href string)` | Loads a same-origin stylesheet after the panel's own and the theme's. |

The installer holds no panel services. The database, audit recorder, queue, storage, and broker are not reachable from it; a plugin's resources get them from the panel they are registered on, like any other resource.

## Installing

```go
panel := sight.New("admin", sight.WithPolicy(policy), sight.WithSubject(fn),
	sight.WithPlugins(Reports{}),
)
// or, before the panel serves:
err := panel.Use(Reports{})
```

`WithPlugins` collects plugins and installs them, in order, at the end of `New`; their errors surface with the panel's other definition errors when it is adopted or mounted. `Use` installs immediately and returns every error at once. Like `Register`, `Use` fails once the panel has started serving.

`panel.Plugins()` returns the installed IDs in installation order. `panel.InspectJSON()` (and so `fletch ax inspect admin`) lists them under `"plugins"`, always as an array.

## Rules

- **ID.** `PluginID()` must match `^[a-z][a-z0-9-]*$`. An empty or invalid ID is an error, and so is a second plugin with an ID the panel already has.
- **Atomic.** If `Install` returns an error, panics, or any `Register`, `Dashboard`, or `Stylesheet` call it made was invalid, nothing the plugin added stays: resources, pages, widgets, nav groups, stylesheets, and the ID are all rolled back. A plugin that ignores the error `Register` returned still fails.
- **Stylesheets.** `href` must be a same-origin absolute path (`/static/x.css`, a query string is fine). External URLs, `//host/...`, `javascript:`, relative paths, and paths with quotes, angle brackets, spaces, or backslashes are rejected. Repeating an href adds it once. The panel does not serve the file; mount it yourself.
- **No extra privileges.** Plugin resources, pages, and widgets go through the same checks as any others: `<id>:access`, `<kind>:<verb>`, row scopes, `Can`, field `Can`, and the audit trail. `Panel.Permissions()` includes every permission they check, so seed roles from it.
- **Definitions only.** `Install` runs during `New` or `Use`, possibly before the panel has a database or a policy. Do no I/O there; do it in resource repositories, metric functions, and views.

## Styling

Sight's CSS custom properties keep the `--admin-*` prefix (for example `--admin-accent`, `--admin-on-accent`), used consistently in `internal/assets/admin.css`, `ui/`, and `Theme.Tokens`. Plugin stylesheets override or extend them:

```css
:root {
	--admin-accent: light-dark(#0b6bcb, #4aa3ff);
}
.reports-grid { border: 1px solid var(--admin-hairline); border-radius: var(--admin-radius); background: var(--admin-raised); color: var(--admin-ink); }
```

The tokens are `--admin-` plus: `accent`, `accent-tint`, `on-accent`, `canvas`, `raised`, `sunken`, `sidebar`, `topbar`, `row`, `control`, `control-border`, `ink`, `ink-2`, `muted`, `hairline`, `hairline-strong`, `focus`, `needle`, `neutral`, `info`, `success`, `warning`, `danger`, `font-sans`, `font-mono`, `radius`, `radius-sm`, `radius-lg`, and `shadow-pop`.

Use `light-dark()` so a plugin follows the light and dark themes. The panel's strict CSP allows stylesheets only from its own origin and forbids inline `style` attributes, so ship CSS as a file. Prefix plugin class names with the plugin ID to avoid clashing with the panel's.

## First-party plugins

- **`github.com/fletchhq/sight/quiversight`** (`PluginID: "quiver"`): manages a Quiver job queue from a Sight panel — dashboard job-count metrics, a jobs inspector with state/queue/kind filters and detail view, queues with pause/resume, and schedules with run-now, all RBAC-gated and audited. See [quiversight.md](quiversight.md).
