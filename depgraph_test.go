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
