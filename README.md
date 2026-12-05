# Sight

A general-purpose dashboard and admin panel builder driven by typed Go definitions, for [Fletch](https://github.com/fletchhq/fletch) apps or any `net/http` server. It works for back-office admin panels or any custom dashboard.

A panel gives you indexes with search, sort, filters, lenses, saved views, and CSV export; detail views with relation managers; create and edit forms; typed sync and queued actions; signed uploads; SVG dashboard metrics; a command palette; and custom pages. Every request and Live event is checked against an `rbac` policy and every write is audited. Pure Go (`CGO_ENABLED=0`), no Node, strict CSP.

```go
panel := sight.New("admin",
	sight.WithPolicy(policy),
	sight.WithSubject(subjectForUser),
	sight.WithPlugins(reports.Plugin{}),
)
if err := panel.Register(ProductResource(), OrderResource(repo)); err != nil {
	return err
}
fletch.MountAdmin(app, panel) // serves /admin
```

`*sight.Panel` implements `fletch.AdminPanel`, so the root `fletch` module needs no dependency on Sight, and Sight depends only on Fletch leaf modules.

## Plugins

A `sight.Plugin` packages resources, pages, dashboard widgets, nav groups, and a stylesheet under one ID, installed with `sight.WithPlugins` or `panel.Use`. See [docs/plugins.md](docs/plugins.md).

## Layout

| Path | |
|---|---|
| `/` | `package sight`: panels, resources, actions, widgets, plugins |
| `sighttest/` | In-process HTTP and Live test client, `LeakScan`, state store suite |
| `ui/` | Crest components for custom pages |
| `examples/shop/` | A shop back office on SQLite (its own module) |
| `examples/kitchensink/` | Every field, filter, action, widget, and `ui` component on one panel (its own module) |
| `docs/` | [sight.md](docs/sight.md), [plugins.md](docs/plugins.md) |
| `skills/sight/` | Agent skill |

## Develop

```sh
GOWORK=off CGO_ENABLED=0 go test -race ./...
scripts/lint.sh
```

`scripts/lint.sh` needs golangci-lint v2.15.0. `examples/shop` and `examples/kitchensink` are separate modules that use a local `replace` for Sight.

To see every widget at once, run the kitchen sink and open the URL it prints (`PORT` changes the port):

```sh
cd examples/kitchensink && go run .   # http://127.0.0.1:8080/admin
```

## Docs & agent skills

When `github.com/fletchhq/sight` is in a Fletch app's `go.mod`, `fletch ax sync` and `fletch docs` automatically discover and sync its `docs/` and `skills/`.

## License

MIT or Apache-2.0, at your option: [LICENSE-MIT](LICENSE-MIT), [LICENSE-APACHE](LICENSE-APACHE).
