// Command kitchensink serves a Sight panel that shows every widget at once,
// over a seeded in-memory SQLite database:
//
//	go run .            # http://127.0.0.1:8080/admin
//	PORT=9000 go run .  # http://127.0.0.1:9000/admin
//
// Everyone is signed in as an owner: the demo authenticator is for local use
// only. Data and uploads live in memory and are gone when it stops.
package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/fletchhq/fletch/auth"
	"github.com/fletchhq/fletch/auth/rbac"
	"github.com/fletchhq/fletch/nock/sqlite"
	"github.com/fletchhq/sight/examples/kitchensink/kitchensink"
)

type demoAuth struct{}

func (demoAuth) Authenticate(*http.Request) (string, error) { return "demo", nil }
func (demoAuth) Describe() auth.Description                 { return auth.Description{Provider: "demo"} }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := sqlite.Open("file:kitchensink?mode=memory&cache=shared")
	if err != nil {
		log.Fatal(err)
	}
	app, err := kitchensink.NewApp(ctx, db, kitchensink.Config{
		Auth: demoAuth{},
		Subject: func(context.Context, string) (rbac.Subject, error) {
			return rbac.Subject{Roles: []string{"owner"}, Attrs: map[string]any{"name": "Demo Owner"}}, nil
		},
		CSRFSecret: "kitchensink-demo-csrf-secret-0123456789",
	})
	if err != nil {
		log.Fatal(err)
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	addr := "127.0.0.1:" + port
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("kitchensink: %v (set PORT to use another port)", err)
	}
	ln.Close()
	fmt.Printf("Sight Kitchen Sink: open http://%s/admin\n", addr)
	if err := app.ListenAndServe(ctx, addr); err != nil {
		log.Fatal(err)
	}
}
