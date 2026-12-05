package sight_test

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

const fletchRoot = "github.com/fletchhq/fletch"

func TestDependsOnFletchLeafModulesOnly(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", "./...")
	cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, pkg := range strings.Fields(string(out)) {
		if pkg == fletchRoot {
			t.Errorf("sight depends on the %s meta-module", fletchRoot)
		}
	}
}

func listDeps(t *testing.T, pkg string) []string {
	t.Helper()
	cmd := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", pkg)
	cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list %s: %v", pkg, err)
	}
	return strings.Fields(string(out))
}

// Panels that never use the rich text editor must not link it.
func TestRootDoesNotImportRichtext(t *testing.T) {
	for _, pkg := range listDeps(t, ".") {
		if pkg == "github.com/fletchhq/sight/richtext" || strings.HasPrefix(pkg, "github.com/fletchhq/sight/richtext/") {
			t.Errorf("root sight package depends on %s", pkg)
		}
	}
}

// Panels without a job queue must not link the Quiver plugin.
func TestRootDoesNotImportQuiversight(t *testing.T) {
	for _, pkg := range listDeps(t, ".") {
		if pkg == "github.com/fletchhq/sight/quiversight" || strings.HasPrefix(pkg, "github.com/fletchhq/sight/quiversight/") {
			t.Errorf("root sight package depends on %s", pkg)
		}
	}
}

// A public site renders rich text without linking the admin panel.
func TestRichtextDoesNotImportSight(t *testing.T) {
	for _, pkg := range listDeps(t, "./richtext") {
		if pkg == "github.com/fletchhq/sight" {
			t.Error("richtext depends on github.com/fletchhq/sight")
		}
	}
}

func TestGoModHasNoRootRequireOrReplace(t *testing.T) {
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(fletchRoot) + `\s+v`).Match(b) {
		t.Errorf("go.mod requires the %s meta-module", fletchRoot)
	}
	if regexp.MustCompile(`(?m)^replace\b`).Match(b) {
		t.Error("go.mod has a replace directive")
	}
}
