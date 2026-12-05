# Sight

`github.com/fletchhq/sight` builds back-office panels from typed Go definitions. A panel gives you an index with search, multi-column sort, filters, lenses, saved views, column toggles, pagination, and CSV export; a detail view with tabbed relation managers; create and edit forms; typed sync and queued actions; signed-token uploads; pure-SVG dashboard metrics; a `Cmd+K` command palette; and custom pages.

Sight is a standalone module (`github.com/fletchhq/sight`, `package sight`). It requires only Fletch leaf modules and never pulls in root `github.com/fletchhq/fletch` (`depgraph_test.go` enforces it). It builds pure Go with `CGO_ENABLED=0`, has no Node or npm build step, and ships with committed `*_crest.go` views and components. Its API is unfrozen.

Features can be packaged and shared as plugins; see [plugins.md](plugins.md). For rich text rendering, the embedded WYSIWYG editor, and custom string-field widgets, see [richtext.md](richtext.md).

## Panels and mounting

Create a panel with `sight.New(id, opts...)`, register resources, and mount it on a Fletch app or a standalone mux:

```go
panel := sight.New("admin",
	sight.WithBrand(sight.Brand{Name: "Meridian Supply"}),
	sight.WithPolicy(policy),           // *rbac.Policy, required
	sight.WithSubject(subjectForUser),  // func(ctx, userID) (rbac.Subject, error), required
	sight.WithTxAudit(sight.SQLAudit),  // audit rows commit with the write
	sight.WithMarkdown(renderMarkdown), // optional; overrides the built-in pure-Go sanitizing renderer
)
if err := panel.Register(ProductResource(), OrderResource(repo)); err != nil {
	return err
}
if err := fletch.MountAdmin(app, panel); err != nil { // serves /admin
	return err
}
```

`fletch.MountAdmin(app, panels...)` connects panels through structural interfaces (`AdminHost` and `AdminPanel`, with `Path`, `Handler`, `Adopt`, and `LiveHandlers()`), keeping root `fletch` free of a `sight` dependency. It hands each panel the app's Nock database, audit recorder, authenticator, and Alpine bundle unless the panel sets its own, validates every panel before mounting anything, and registers each panel's Live handlers with `app` so `App.EvictLiveBinding` ends sessions on logout and graceful shutdown closes them cleanly. Mount multiple panels on one app with `sight.WithPath("/partners")`.

### Panel options

| Option | Purpose |
| --- | --- |
| `WithPath(path)` | URL prefix for the panel (defaults to `/<id>`) |
| `WithBrand(sight.Brand{Name: ...})` | Panel display name and brand styling |
| `WithPolicy(*rbac.Policy)` | Required RBAC policy checked on every request and Live event |
| `WithSubject(fn)` | Required `func(ctx, userID) (rbac.Subject, error)` resolver |
| `WithDB(...)` | Nock database for repositories and default `NockState` |
| `WithAuth(...)` | Authenticator for standalone panels or overrides |
| `WithAudit(...)` | Audit recorder for standalone panels or overrides |
| `WithTxAudit(sight.SQLAudit)` | Writes audit records inside the database write transaction |
| `WithState(StateStore)` | Storage for saved views, column toggles, action runs, and upload ledger |
| `WithMarkdown(fn)` | Optional `func(string) (string, error)` renderer override for `Markdown` fields (Sight ships with a built-in pure-Go XSS-sanitizing default) |
| `WithLoginURL(url)` | Redirect target for unauthenticated page requests |
| `WithCSRFSecret(...)` / `WithCSRFToken(...)` | CSRF source for standalone panels |
| `WithLiveOptions(...)` | Extra Live options; cannot override the event authorizer, CSRF token, session binding, layout, or SSE+POST transport |
| `WithDashboard(widgets...)` | Dashboard metrics and widgets |
| `WithNav(Group(...))` | Navigation groups and ordering |
| `WithClock(...)` | Clock override for tests |
| `WithQueue(...)` | Quiver queue for async actions |
| `WithPubSub(...)` | PubSub backend for live action progress across nodes |
| `WithStorage(...)` | `storage.Store` for `File` and `Image` fields |
| `WithImages(...)` | `images.Service` for `Image` fields |
| `WithImpersonation(im)` | Serves `POST <path>/_impersonation/exit` and its button in the impersonation banner |

Other panel methods: `panel.Register(resources...) error`, `panel.Use(plugins...) error`, `panel.Plugins() []string`, `panel.Permissions() []string` (every permission the panel checks), and `panel.InspectJSON() ([]byte, error)` (panel metadata for `fletch ax inspect admin`, including the installed `plugins`).

### Standalone mounting

Without Fletch, call `sight.Mount(mux, panels...)` on an `http.ServeMux`. It mounts each panel under its path and serves the shared Live and Alpine scripts once across all panels. For other routers, use `panel.Routes()` or `panel.Mount(r)` on a `router.Router`. A standalone panel must set `WithAuth` and a CSRF source (`WithCSRFSecret` or `WithCSRFToken`), and applies `sight.StrictCSP()`.

### Root Path on a Dedicated Host

To serve the panel at `/` on its own hostname, pass `sight.WithPath("/")` and mount it with `fletch.MountAdminHost`:

```go
fletch.MountAdminHost(app, "admin.example.com", panel)
```

Root-mounted panels emit clean single-slash URLs and scope the CSRF cookie to `/`. Reserved framework paths (`/healthz`, `/readyz`, `/metrics`, `/assets/`, and `/_fletch/*`) are preserved and never swallowed by the panel.

`sight.WithPath("/")` is rejected if passed to `fletch.MountAdmin(app, panel)` on a shared router, preventing the panel from shadowing your application's routes.

### Live transport

Panel pages talk to Live over SSE+POST only, never WebSocket. Every client write is a POST carrying the page's CSRF token. Live sessions bind to the authenticator's `BindingKey` (such as `auth.SessionCookie`), so logging out terminates active Live sessions.

## Resources, repositories, and fields

Define a resource from a Go row struct, an ID type, a repository, and fields:

```go
repo := sight.NockRepo[Product](Products, ProductID,
	sight.Scope(vendorScope),        // added to every query and write
	sight.Version(ProductUpdatedAt), // optimistic locking
)

sight.NewResource("products", repo,
	sight.Labels("Product", "Products"),
	sight.InGroup("Catalog"),
	sight.Icon("package"),
	sight.NavOrder(10),
).
	Key(func(p *Product) int64 { return p.ID }).
	Title(func(p *Product) string { return p.Name }).
	Fields(
		sight.Text("name", sight.Get(func(p *Product) string { return p.Name })).
			Col(ProductName).Required().Sortable().Searchable(),
		sight.Money("price_cents", sight.Get(func(p *Product) int64 { return p.PriceCents }), "USD").
			Col(ProductPrice).Min(0),
		sight.Money("cost_cents", sight.Get(func(p *Product) int64 { return p.CostCents }), "USD").
			Col(ProductCost).Can("product:see-cost").Sensitive(),
	)
```

A resource builder supports `.Key(fn)`, `.Title(fn)`, `.Fields(...)`, `.Sections(...)`, `.Filters(...)`, `.Lenses(...)`, `.Relations(...)`, `.Actions(...)`, `.Pages(...)`, and `.Cards(...)`.

Navigation options work on both resources and custom pages: `InGroup(name)`, `Icon(name)`, `NavOrder(n)`, `NavBadge(fn)`, `Hidden()`, and `Can(perm)`. Resources also take `Labels(singular, plural)`.

### Repositories

- `sight.NockRepo[T](table, idCol, opts...)` reads and writes through the panel's transaction.
  - `sight.Scope(fn)` adds a tenant or partner predicate to every query and write.
  - `sight.Unscoped()` marks a deliberately unscoped `NockRepo` and silences `W0708`.
  - `sight.Version(col)` turns on optimistic locking. The edit form reads the row and its version column in one statement, so a save cannot pair a stale row with a newer version.
- Custom repositories implement `sight.Repository[T, ID]` (`List`, `Find`) and, when writable, `sight.Writer[T, ID]` (`Create`, `Update`, `Delete`). A resource whose repository does not implement `Writer` is read-only and exposes no create, edit, or delete routes.

### Field kinds and modifiers

Core field kinds:

- Text and rich input: `Text`, `Textarea`, `Markdown` (built-in pure-Go XSS-sanitizing preview; override with `WithMarkdown`, or attach the WYSIWYG editor from `sight/richtext/editor` via `.Widget(...)`), `JSON`, `KeyValue`
- Numbers and money: `Number`, `Money` (integer minor units, exact decimal parsing, formatted with `sight.FormatMoney`)
- Choices and state: `Boolean`, `Toggle`, `Select`, `MultiSelect`, `Tags`, `Status` (read-only on forms unless `.Editable()`), `Badge`
- Dates: `Date`, `DateTime`
- Media: `File`, `Image`, `Files`, `Images` (see Signed-token file and image uploads below)

Modifiers and server-side hooks:

- `sight.Get(fn)` extracts the field value from the row.
- `.Col(col)` binds the field to a Nock column for sorting, searching, and persistence.
- `.Required()`, `.Min(n)`, `.Sortable()`, `.Searchable()` configure validation and index behavior.
- `.Can(perm)` hides the field completely when unauthorized (never rendered or sent in payloads).
- `.CanEdit(perm)` makes the field read-only on forms when unauthorized.
- `.Sensitive()` omits the field from CSV exports and `Cmd+K` global search.
- `.AuditValues()` records before and after values in audit entries for this field.
- `.DependsOn(...)`, `.VisibleWhen(...)`, `.OptionsFunc(...)`, and `.DefaultFunc(...)` all run on the server. A submitted value outside the current server-computed options never saves.
- `.Span(n)` spans `1` or `2` columns inside a 2-column section (`Textarea`, `Markdown`, `JSON`, `KeyValue`, `Files`, and `Images` default to `Span(2)`; other fields default to `Span(1)`).
- `.HideWhenEmpty()` omits empty values on detail pages and on read-only fields in forms; non-hidden empty read-only fields display as a muted `"—"`.
- `.WriteOnly()` marks a form-only input that accepts a `nil` getter, starts empty, and is never read back. Non-empty submitted values arrive in `Changes` and write to `Col` if set; empty submissions are omitted.
- `.Action(a FieldAction)` attaches one row action beside the field value on both detail pages and edit forms (auto-registers the action, rejects bulk-only actions, and falls back to the page header if the field is hidden).
- `.Widget(w sight.Widget)` attaches a custom widget (such as `editor.New(...)` from `sight/richtext/editor`) to a string field; see [richtext.md](richtext.md).

### Form and detail sections

Group form and detail fields into cards with `sight.Section[T]` and `res.Sections(...)`. Callers pass `[T]` explicitly because Go does not infer `T` from a variadic interface argument (same as `sight.Action[T, ID, In]`):

| Function / Method | Purpose |
| --- | --- |
| `sight.Section[T](title, fields...)` | Creates a 2-column `*SectionDef[T]` card |
| `.Help(text)` | Adds help text under the section title on forms (omitted on detail pages, capped at `65ch`) |
| `.Columns(n)` | Sets `1` or `2` columns (other values fail at registration) |
| `.Aside()` | Renders the section in a sticky right rail (`320px` on desktop, stacked below on narrow screens) with compact label/value rows |
| `res.Sections(ss...)` | Registers sections on the resource |

- Flat `res.Fields(...)` still works unchanged. Fields not placed in any section render first in a default `"Details"` section.
- Sections render as grouped `.section-card` cards on both forms and detail pages.
- On create forms (`/new`), read-only fields are omitted. An `.Aside()` section containing only read-only fields does not render on create.
- Read-only fields on forms render as display-only values (plain text, badges, or file links) instead of disabled input boxes.
- Form containers cap width at `1000px` without an aside and `1180px` with an aside so inputs stay readable on wide monitors.
- Boolean checkboxes render inline with visual weight matching surrounding inputs rather than a raised card.
- On edit forms, an attached `Field.Action` runs its dialog outside the main `<form>`, refreshes the record while preserving unsaved edits, and updates the record version so subsequent saves do not hit optimistic-lock conflicts.

```go
res.Sections(
	sight.Section[SinkItem]("Basics", name.Span(2), email, category).Help("Core identity fields."),
	sight.Section[SinkItem]("Content", body, sight.Text[SinkItem]("change_note", nil).Col(SinkChangeNote).WriteOnly()).Columns(1),
	sight.Section[SinkItem]("Files", attachment, cover,
		sight.Images("gallery", sight.Get(func(it *SinkItem) []string { return list(it.Gallery) }),
			sight.Upload{Prefix: "sink/gallery", MaxBytes: 2 << 20, MaxFiles: 6}).ColJSON(SinkGallery)),
	sight.Section[SinkItem]("Record", health, contact.ReadOnly(), site.ReadOnly().HideWhenEmpty()).Aside(),
)
quantity.Action(restock())
```

## Relations

Register associations on a resource with `.Relations(...)`:

- `BelongsTo` renders a single selected value with Clear and change/chevron controls, opening an async server-searched popover on click (closing on `Escape` or click-away under strict `@alpinejs/csp`). Queries run through the target resource's RBAC policy and data `Scope`.
- `HasMany`, `HasManyVia`, and `BelongsToMany` render tabbed relation managers on detail views, and on edit views when `.Inline()` is set.

Relation managers support attaching and detaching existing rows, creating child records in a modal with the foreign key locked to the parent, and editing or deleting child rows inline. Every inline save and delete rechecks authorization, parent membership, and audit logging on the server.

## Filters, lenses, saved views, and CSV export

- **Filters**: register composable SQL filters with `.Filters(...)` using `SelectFilter`, `BooleanFilter`, `DateRangeFilter`, or custom filters.
- **Lenses**: register named preset queries with `.Lenses(...)`.
- **Saved views and column toggles**: users can save filter/sort combinations and toggle visible columns. Both persist per user in the panel's `StateStore`.
- **URL round-trip**: active filters, sort order, lens, and page number live in the URL and survive reloads and shared links.
- **CSV export**: streams formula-safe CSV. Leading `=`, `+`, `-`, `@`, `\t`, and `\r` characters are neutralized to block spreadsheet formula injection. Columns hidden by `Can` or marked `Sensitive` are omitted, and every export writes an audit record.

## Typed actions and async runs

Define typed actions with `Action[T, ID, In]` via `ActionBuilder` and attach them with `.Actions(...)`:

- **Scope**: `.Row()`, `.Bulk()`, or `.Both()`.
- **Input and confirmation**: typed modal input forms, `.Validate(...)`, `.Confirm(title, body)`, and `.When(...)` per-row availability checks.
- **Sync execution**: `.Run(...)` executes in a transaction; with `WithTxAudit`, the audit entry commits in the same transaction.
- **Async execution**: `.Queue(...)` dispatches work to Quiver (`WithQueue`). Pair it with `.JobKind(kind)` to link the action to its `quiver.Handle` for `fletch ax inspect admin` and `W0702` validation.

### Idempotency, transactions, and live progress

Every submission carries an idempotency run ID. Concurrent or repeated submits with the same run ID execute once.

When the Quiver driver supports transactions (`EnqueueTx`), the panel commits the run row, the job enqueue, and the audit entry atomically. With nontransactional queue drivers, the panel rolls back database writes if enqueue fails, and `RunMiddleware` snoozes briefly (up to 5s) when a worker picks up a job before the triggering transaction commits.

Inside a job handler, read run metadata with `RunFrom` / `RunMeta`, enqueue with `Enqueue`, and report live progress with `sight.Progress(ctx, ...)`. Progress updates fan out over `WithPubSub` into `live.Subscribe` (`WatchRun`) to update the run tray and toasts across single or multiple nodes, with automatic polling fallback when PubSub is absent.

Two-person approval workflows (for example, requiring a second operator to approve a payout) are built in application code using Sight's policy and action hooks; v1 does not include a built-in two-person approval primitive.

## Signed-token file and image uploads

`File`, `Image`, `Files`, and `Images` fields render a dropzone UI wired to `WithStorage` (`storage.Store`) and `WithImages` (`images.Service`).

- **Single-file (`File` / `Image`):** Once a file is uploaded or already present on an edit form, the drop zone hides and only the file card or thumbnail with a Remove button is shown. Clicking Remove clears the value and restores the drop zone.
- **Multi-file (`Files` / `Images`):** Bind to `[]string` fields with `sight.Upload{MaxFiles: ...}` (defaults to `10`). Uploaded cards and thumbnails render inside the unified drop zone container with per-item Remove buttons and an Add/Drop slot.

- Direct uploads work with `storage.Memory` and local disks.
- Presigned exact-size `PUT` uploads work with any `storage.UploadSigner` (such as `storage/s3`).

The browser never chooses or submits arbitrary storage keys. The server issues a signed upload token, validates uploaded magic bytes (rejecting MIME/content mismatches), records the upload in `admin_uploads`, and consumes the ledger entry atomically inside the record-save transaction. Call `SweepUploads` on a schedule to clean up orphaned uploads safely.

When using direct-to-S3 presigned uploads under a strict CSP, call `sight.CSPSources(...)` and include the returned origins in `connect-src`.

## Dashboard widgets and pure-SVG metrics

Attach widgets to the panel dashboard with `WithDashboard(...)`:

- `ValueMetric`: KPI total with period-over-period delta
- `TrendMetric`: pure-SVG line or bar chart
- `PartitionMetric`: pure-SVG donut or stacked breakdown
- `TableWidget`: compact tabular summary
- `WidgetOf`: custom widget wrapper

Nock query helpers cover common aggregations: `CountOf`, `SumOf`, and `TrendOf`.

Metric options and types: `.Ranges(...)`, `.LowerIsBetter()`, `.Snapshot()` (a figure of now, such as pending jobs, shown with no comparison to the previous range), `.Help(...)`, `Range.Previous`, `RangeDef.Resolve`, `Bucket` (`Day`, `Week`, `Month`), and `Tone` (`Neutral`, `Info`).

Charts render on the server as accessible SVG (`role="img"`, `<title>`, `aria-label`) with zero JavaScript charting libraries. Each widget runs in isolation: if one widget query fails, that card shows an error state while the rest of the dashboard still renders. Custom dashboard integrations can hook into `Panel.MountDashboard` and `Panel.DashboardEvent`.

## Global search (`Cmd+K`)

`Panel.MountPalette` and `Panel.PaletteEvent` power the `Cmd+K` Live command palette. A search fans out across registered resources as the current subject under each resource's `Scope` and permissions. Results are capped per resource, queries are rate-limited to 10 per second, and `Sensitive` fields are never searched.

## Custom pages and `sight/ui`

Build bespoke back-office screens with `CustomPage` (standalone panel page) and `RecordPage` (per-record tab or sub-page), or attach extra panels to a resource via `Resource.Pages(...)` and `Resource.Cards(...)`. Pages accept the same navigation options as resources, except `Labels` (`InGroup`, `Icon`, `NavOrder`, `NavBadge`, `Hidden`, `Can`). Set `Can` on every `RecordPage` (missing `Can` triggers `W0709`).

Context helpers available in page handlers and Live callbacks:

- `CurrentRecord`, `CurrentID`, `Actor`
- `Notify(c *live.Ctx, tone, msg)` (pushes an `admin:toast` notification)
- `Require` (asserts a permission inside custom handlers)

`sight/ui` exports the Crest components (with committed `*_crest.go` files) used by built-in views: `Card`, `Table`, `Button`, `Field`, `Badge`, `Dialog`, `Toast`, `Pagination`, `EmptyState`, `Stat`, `Widget`, `Chart`, `Sparkline`, and `Progress`.

## Soft Deletes

Soft-delete UI support is opt-in per resource with `sight.WithSoftDeletes()`. Enable it on any resource backed by a `SoftDeletable[T, ID]` repository, including `NockRepo` configured with `SoftDelete(col)`.

When enabled:

- The list view gains a **Trashed** filter (`Active` by default, plus `With trashed` and `Only trashed`).
- The standard **Delete** action performs a soft delete instead of removing the row.
- Search, relation pickers, detail views, edit forms, exports, and relation lookups remain active-only.
- Row and bulk **Restore** and **Force delete** actions appear for trashed records. Both are gated by `<kind>:restore` and `<kind>:force_delete` permissions and recorded through `WithTxAudit`.

## Access control

Every HTTP request and every Live event is checked across six layers:

| Layer | Check |
| --- | --- |
| Panel | `<id>:access` |
| Resource | `<kind>:list`, `view`, `create`, `update`, `delete` |
| Row | Policy's `RegisterResource` check with the loaded row |
| Field | `Can` (never rendered or sent) and `CanEdit` |
| Action | `<kind>:<key>` and `.When(...)` |
| Data scope | `NockRepo` `Scope` or custom repository filter |

Every edit-form Live event (change, preview, save) re-reads the row through the repository's scope and re-runs the row policy before acting. Unauthenticated page requests redirect to `WithLoginURL`; other unauthenticated requests return `401`. Submitting a field the subject cannot edit is refused and audited.

## Audit logging

Creates, updates, deletes, exports, and actions write an `audit.Record` with action `admin.<kind>.<verb>`, resource `<kind>/<id>`, and the list of changed field names. Before and after values are recorded only for fields marked `.AuditValues()`.

Denied attempts are recorded as `denied`, covering missing panel access (`admin.access`), resource or row denials (`admin.<kind>.<view>`), refused form events or fields, denied actions, and denied deletes.

With `WithTxAudit(sight.SQLAudit)`, the audit row writes inside the mutation's database transaction; if audit fails, the write rolls back. `sight.SQLAudit` targets the `fletch_audit_log` table from `audit/postgres` (SQLite works with the same columns). Marking a panel or action with `RequireTxAudit` without configuring `WithTxAudit` is caught at check time by `W0707`.

Custom pages and plugins record their own events with `sight.Audit(ctx, action, resource, meta)`, always a success, or `sight.AuditEvent(ctx, audit.Event{...})`, which keeps the event's `Outcome` so failures and denials are recorded as such. Inside `sight.Tx` both join the transaction under `WithTxAudit`; outside one, `AuditEvent` uses the panel's recorder or, with only `WithTxAudit`, a transaction of its own.

Events of an impersonated request keep the impersonated user as `Actor` and add `impersonator_id`, the real user, to `Metadata`, whether or not the panel has `WithImpersonation`.

### Impersonation

While an admin impersonates a user (see the Fletch authentication guide, audited impersonation), every panel page shows a high-contrast banner naming both users. With `sight.WithImpersonation(im)` the banner has an "Exit impersonation" button that posts, with the CSRF token, to `<path>/_impersonation/exit` (`/_impersonation/exit` on a root panel); it ends the impersonation and redirects to the panel. The exit does not need the panel permission. An impersonated user without panel access gets a `403` page with the banner instead of a bare error. `panel.ImpersonationExitPath()` gives the URL for an app layout's own exit button. Start impersonations from your own action or handler with `im.Start`.

## Panel state

Panels store saved views, column preferences, action runs, and the upload ledger in a `StateStore` (`WithState`). The default is `sight.NockState` backed by `WithDB`, falling back to `sight.MemoryState()` (single process only) when no database is set.

`sight.Tables` exports the Nock table definitions for `admin_saved_views`, `admin_column_prefs`, `admin_runs`, and `admin_uploads`. Include `sight.Tables` in your app's Nock schema so `fletch db generate` manages them in normal migrations; Sight never executes DDL at runtime. Verify custom `StateStore` implementations against `sighttest.StateStoreSuite`.

## Theme, fonts, and strict CSP

Styles use `--admin-*` CSS custom properties (the prefix is kept across the rename so existing themes keep working; see [plugins.md](plugins.md#styling)) with `light-dark()`, following the OS theme automatically with a per-user light/dark toggle. Brand overrides serve from a hashed `theme.css`. No markup emits inline `style` attributes, and Alpine runs as `@alpinejs/csp`, so the CSP needs neither `'unsafe-eval'` nor `'unsafe-inline'`.

Inter and JetBrains Mono ship embedded as local Latin variable `woff2` subsets (SIL OFL 1.1) next to the stylesheet, so `font-src 'self'` works with zero external CDN requests. Under `MountAdmin`, the app's `router/secure` middleware sets the CSP; standalone panels use `sight.StrictCSP()` (plus `sight.CSPSources(...)` in `connect-src` for direct-to-S3 uploads).

## CLI, AX inspection, and `fletch check`

- `fletch make resource <Name> [--module m] [--table t] [--panel p] [--json]` generates a resource and test from your Nock schema (`modules/<m>/admin_<table>.go`, `admin_<table>_test.go`, `AdminResources()` in `modules/<m>/admin.go`, `bootstrap/admin.go` on first use) and adds `sight` and `auth/rbac` to `go.mod`.
- `fletch make admin-page <Name> [--module m] [--panel p] [--record <resource>] [--json]` scaffolds a custom admin `CustomPage`, or a `RecordPage` on `<resource>` with `--record`.
- `fletch ax inspect admin [--json]` reports mounted panels, resources, fields, filters, lenses, relations, actions, pages, and widgets. It builds the app binary and runs it with `--fletch-inspect`, without starting the server; with no app it prints `[]`. `ax` stays stdlib-only (`Registry.SetAdmin`, `Registry.Admin()`, `InspectReport.Admin`).

When `go.mod` requires `github.com/fletchhq/sight`, `fletch check` runs diagnostics `W0700`–`W0709` automatically (every diagnostic links to `Doc: admin`):

| Code | Severity | Meaning |
| --- | --- | --- |
| `W0700` | error | Field bound to a column missing from `snapshot.json` |
| `W0701` | warning | `Money` field bound to a column that is not an integer of minor units |
| `W0702` | error | Queued action's `JobKind` has no matching `quiver.Handle` |
| `W0703` | error | Relation or filter targets a resource not registered on the panel |
| `W0704` | warning | `Sensitive` field has no `Can` permission |
| `W0705` | info | `Sortable` field's column has no index |
| `W0706` | error | Resource is missing `Key` or `Title` |
| `W0707` | error | `RequireTxAudit` used without `WithTxAudit` on the panel |
| `W0708` | warning | Panel not open to `*` uses `NockRepo` with neither `Scope` nor `Unscoped` |
| `W0709` | warning | `RecordPage` has no `Can` permission |

## Testing with `sight/sighttest`

`sight/sighttest` drives a panel over HTTP and Live in-process:

- `sighttest.New(t, handler)`, `.As(user)`, `Get`, `Post` (CSRF-aware), `Live(path).Push(event, payload)`, `Submit`, `Click`, and `HandlerRef`.
- `sighttest.Auth` and `sighttest.Subjects` replace real authentication in tests.
- `sighttest.StateStoreSuite` tests custom `StateStore` implementations.
- `sighttest.LeakScan` crawls a panel as each configured subject across pages, Live views, `Cmd+K` searches (`Searches`), CSV exports, relations, and custom `Probe`s (`MaxPages` defaults to 400), failing the test if any tenant or partner sentinel value leaks to another subject.

`examples/shop` demonstrates all of these features end to end on SQLite and Postgres 17, including headless Chromium strict-CSP acceptance tests. `examples/kitchensink` puts every field kind, filter, lens, relation, action, dashboard widget, and `sight/ui` component on one panel over seeded in-memory SQLite: `cd examples/kitchensink && go run .` serves it at `http://127.0.0.1:8080/admin` (`PORT` overrides the port).

## Plugins

Package reusable back-office features as `sight.Plugin` implementations installed via `sight.WithPlugins(...)` or `panel.Use(...)`; see [plugins.md](plugins.md). For Quiver job-queue inspection and management (running/pending/failed/completed KPIs, jobs list and detail, retry/cancel/delete/purge, queue pause/resume, and schedules), install `github.com/fletchhq/sight/quiversight`; see [quiversight.md](quiversight.md).
