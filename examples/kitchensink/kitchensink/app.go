package kitchensink

import (
	"context"
	"net/http"
	"time"

	"github.com/fletchhq/fletch"
	"github.com/fletchhq/fletch/auth"
	"github.com/fletchhq/fletch/auth/rbac"
	"github.com/fletchhq/fletch/images"
	"github.com/fletchhq/fletch/nock/sqlite"
	"github.com/fletchhq/fletch/quiver"
	"github.com/fletchhq/fletch/storage"
	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/quiversight"
)

// Config is what NewApp needs besides the database.
type Config struct {
	Auth       auth.Authenticator
	Subject    func(ctx context.Context, userID string) (rbac.Subject, error)
	CSRFSecret string
	// Middleware runs before CSRF, such as router/secure with sight.StrictCSP.
	Middleware []func(http.Handler) http.Handler
}

// NewApp migrates and seeds db, then returns a Fletch app with the panel
// mounted at /admin, uploads in memory, the reindex worker registered, and
// the Jobs pages over a seeded demo queue.
func NewApp(ctx context.Context, db *sqlite.DB, cfg Config) (*fletch.App, error) {
	if err := Migrate(ctx, db.StdDB()); err != nil {
		return nil, err
	}
	if err := Seed(ctx, db, time.Now()); err != nil {
		return nil, err
	}
	jobs, err := DemoJobs(ctx, time.Now())
	if err != nil {
		return nil, err
	}
	panel, err := NewPanel(db.StdDB(), sight.WithSubject(cfg.Subject), sight.WithPlugins(quiversight.Plugin(jobs.(quiver.Manager))))
	if err != nil {
		return nil, err
	}
	csrf, err := fletch.CSRF([]byte(cfg.CSRFSecret))
	if err != nil {
		return nil, err
	}
	store := storage.Memory()
	if err := SeedFiles(ctx, store); err != nil {
		return nil, err
	}
	app := fletch.New(fletch.WithNock(db), fletch.WithAuth(cfg.Auth), fletch.WithStorage(store),
		fletch.WithImageOptions(images.WithAuthorizer(sight.ImageAuthorizer(nil))))
	RegisterJobs(app.Quiver())
	app.Use(append(cfg.Middleware, csrf)...)
	app.Router().Mount(MediaBase, MediaHandler(store))
	app.Router().Handle(http.MethodGet, ContentCSSPath, http.HandlerFunc(ServeContentCSS))
	app.Router().Handle(http.MethodGet, quiversight.StylesheetPath, quiversight.StylesheetHandler())
	if err := fletch.MountAdmin(app, panel); err != nil {
		return nil, err
	}
	return app, nil
}
