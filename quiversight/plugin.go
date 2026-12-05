// Package quiversight manages a Quiver job queue from a Sight admin panel:
// job counts on the dashboard, a jobs inspector with state, queue, and kind
// filters and a detail view, and a page of queues and schedules. Operators
// with the manage permission retry, cancel, delete, and purge jobs, pause
// and resume queues, and run schedules now; every change is audited.
//
//	panel := sight.New("admin", ...,
//		sight.WithPlugins(quiversight.Plugin(queue)),
//	)
//	mux.Handle(quiversight.StylesheetPath, quiversight.StylesheetHandler())
//
// Viewing needs "quiver:view" and changing needs "quiver:manage" by
// default. A queue whose driver cannot list stored jobs, such as SQS, or a
// nil queue, shows a notice in place of the jobs.
package quiversight

import (
	"embed"
	"net/http"

	"github.com/fletchhq/fletch/audit"
	"github.com/fletchhq/fletch/auth/rbac"
	"github.com/fletchhq/fletch/live"
	"github.com/fletchhq/fletch/quiver"
	"github.com/fletchhq/sight"
)

// StylesheetPath is where StylesheetHandler is expected by default.
const StylesheetPath = "/_quiver/quiversight.css"

// The default permissions: viewing the pages and widgets, and changing
// jobs, queues, and schedules.
const (
	DefaultViewPermission   rbac.Permission = "quiver:view"
	DefaultManagePermission rbac.Permission = "quiver:manage"
)

// DefaultLimit is how many jobs a list shows by default.
const DefaultLimit = 100

//go:embed quiversight.css
var assets embed.FS

// StylesheetHandler serves the plugin's stylesheet. Mount it at
// StylesheetPath, or at the path given to WithStylesheetPath.
func StylesheetHandler() http.Handler {
	css, err := assets.ReadFile("quiversight.css")
	if err != nil {
		panic(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(css)
	})
}

// Option configures the plugin.
type Option func(*plugin)

// WithGroup names the sidebar group of the plugin's pages. Default "Jobs".
func WithGroup(label string) Option {
	return func(p *plugin) {
		if label != "" {
			p.group = label
		}
	}
}

// WithViewPermission sets the permission the pages and widgets need.
// Default DefaultViewPermission; "" lets anyone with panel access view.
func WithViewPermission(perm rbac.Permission) Option { return func(p *plugin) { p.view = perm } }

// WithManagePermission sets the permission every change needs. Default
// DefaultManagePermission; "" lets anyone who can view change too.
func WithManagePermission(perm rbac.Permission) Option { return func(p *plugin) { p.manage = perm } }

// WithLimit sets how many jobs a list shows. Default DefaultLimit.
func WithLimit(n int) Option {
	return func(p *plugin) {
		if n > 0 {
			p.limit = n
		}
	}
}

// WithStylesheetPath sets where the panel loads the plugin's stylesheet
// from. Default StylesheetPath.
func WithStylesheetPath(path string) Option { return func(p *plugin) { p.stylesheet = path } }

// WithPanelPath is the panel's mount path, which dashboard widgets link
// under. Default "/admin".
func WithPanelPath(path string) Option {
	return func(p *plugin) {
		if path != "" {
			p.panelPath = path
		}
	}
}

// WithoutDashboard keeps the job count widgets off the panel's dashboard.
func WithoutDashboard() Option { return func(p *plugin) { p.dashboard = false } }

// WithAudit records every change, its denials, and its failures with rec
// in place of the panel's audit trail.
func WithAudit(rec audit.Recorder) Option { return func(p *plugin) { p.rec = rec } }

type plugin struct {
	m          quiver.Manager
	group      string
	view       rbac.Permission
	manage     rbac.Permission
	limit      int
	stylesheet string
	panelPath  string
	dashboard  bool
	rec        audit.Recorder
}

// Plugin returns the Sight plugin, with ID "quiver", that manages m. A nil
// m installs the pages with a notice that there is no queue to manage.
func Plugin(m quiver.Manager, opts ...Option) sight.Plugin {
	p := &plugin{m: m, group: "Jobs", view: DefaultViewPermission, manage: DefaultManagePermission,
		limit: DefaultLimit, stylesheet: StylesheetPath, panelPath: "/admin", dashboard: true}
	for _, o := range opts {
		if o != nil {
			o(p)
		}
	}
	return p
}

func (p *plugin) PluginID() string { return "quiver" }

// The page slugs, served at <panel>/pages/<slug>.
const (
	slugJobs   = "quiver-jobs"
	slugJob    = "quiver-job"
	slugQueues = "quiver-queues"
)

func (p *plugin) Install(in *sight.Installer) error {
	in.Nav(sight.Group(p.group, "package"))
	in.Stylesheet(p.stylesheet)
	if p.dashboard {
		in.Dashboard(p.widgets()...)
	}
	opts := func(icon string, order int, extra ...sight.PageOption) []sight.PageOption {
		o := append([]sight.PageOption{sight.InGroup(p.group), sight.Icon(icon), sight.NavOrder(order)}, extra...)
		if p.view != "" {
			o = append(o, sight.Can(p.view))
		}
		return o
	}
	return in.Register(
		sight.CustomPage(slugJobs, "Jobs", func() live.Component { return &JobsPage{p: p} }, opts("inbox", 0)...),
		sight.CustomPage(slugQueues, "Queues & schedules", func() live.Component { return &QueuesPage{p: p} }, opts("columns", 1)...),
		sight.CustomPage(slugJob, "Job", func() live.Component { return &JobPage{p: p} }, opts("file-text", 2, sight.Hidden())...),
	)
}
