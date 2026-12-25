package app_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
)

// TestArchitecture checks the imports of each source file, including tests
// and files that a build tag excludes on this machine.
func TestArchitecture(t *testing.T) {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Path == "" {
		t.Fatal("cannot read the module path")
	}
	err := fs.WalkDir(os.DirFS("../.."), ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if file != "." && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "testdata" || entry.Name() == "vendor") {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(file, ".go") {
			checkImports(t, info.Main.Path, file)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func checkImports(t *testing.T, module, file string) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "../../"+file, nil, parser.ImportsOnly|parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range f.Imports {
		dep, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		if reason := importViolation(module, file, dep); reason != "" {
			t.Errorf("%s:%d imports %q: %s", file, fset.Position(spec.Pos()).Line, dep, reason)
		}
	}
}

func importViolation(module, file, dep string) string {
	pkg, name := path.Dir(file), path.Base(file)
	test := strings.HasSuffix(name, "_test.go")
	local, ok := strings.CutPrefix(dep, module+"/")
	driver := driverModule != "" && inPackage(dep, driverModule)
	sql := inPackage(dep, "database/sql")
	if sql && driverModule == "" {
		return "keep SQL on the database branches"
	}
	if isFeature(pkg) {
		storage := driver || sql || inPackage(local, "internal/platform/database")
		if storage && (driverPrefix == "" || !strings.HasPrefix(name, driverPrefix)) {
			return "keep storage imports in the database adapter"
		}
		if reason := featureViolation(pkg, name, dep, local); !test && reason != "" {
			return reason
		}
	}
	if !ok {
		host, _, _ := strings.Cut(dep, "/")
		if strings.Contains(host, ".") && !driver {
			return "use the standard library or the project database driver"
		}
		return ""
	}

	switch {
	case local == "internal/testdb" && !test:
		return "only tests may import testdb"
	case test && (local == pkg || local == "internal/testdb"):
		return ""
	case pkg == "internal/app":
		return ""
	case strings.HasPrefix(pkg, "cmd/") && (local == "internal/app" || local == "migrations"):
		return ""
	case pkg == "internal/testdb" && local == "migrations":
		return ""
	case isFeature(pkg) && (strings.HasPrefix(local, "internal/platform/llm/") || strings.HasPrefix(local, "internal/platform/systemone/")):
		return "inject the provider interface in internal/app"
	case strings.HasPrefix(local, "internal/platform/"):
		return ""
	case isFeature(pkg) && pkg != "internal/auth" && local == "internal/auth":
		return ""
	default:
		return "wire features in internal/app"
	}
}

func inPackage(dep, root string) bool {
	return dep == root || strings.HasPrefix(dep, root+"/")
}

func featureViolation(pkg, name, dep, local string) string {
	switch {
	case dep == "os" || inPackage(local, "internal/platform/config"):
		return "inject configuration from internal/app"
	case strings.HasPrefix(name, "http"):
		return ""
	case pkg == "internal/auth" && name == "middleware.go":
		return ""
	case pkg == "internal/auth" && name == "service.go" && dep == "net/http":
		// The session service owns the cookie.
		return ""
	case inPackage(dep, "net/http") || inPackage(local, "internal/platform/web"):
		return "keep HTTP in http*.go"
	}
	return ""
}

func isFeature(pkg string) bool {
	return strings.HasPrefix(pkg, "internal/") && !strings.HasPrefix(pkg, "internal/platform/") &&
		pkg != "internal/app" && pkg != "internal/testdb" && pkg != "internal/platform"
}

func TestArchitectureRules(t *testing.T) {
	const module = "example.org/shop"
	for _, tt := range []struct {
		file, dep string
		allowed   bool
	}{
		{"internal/cart/http.go", module + "/internal/auth", true},
		{"internal/cart/service.go", module + "/internal/user", false},
		{"internal/cart/http.go", "net/http", true},
		{"internal/cart/http.go", module + "/internal/platform/web", true},
		{"internal/cart/checkout.go", "net/http", false},
		{"internal/cart/cart.go", "net/http/httptest", false},
		{"internal/cart/cart_test.go", "net/http/httptest", true},
		{"internal/cart/cart.go", module + "/internal/platform/web", false},
		{"internal/cart/http.go", module + "/internal/platform/database", false},
		{"internal/cart/cart.go", "database/sql/driver", false},
		{"internal/cart/service.go", "os", false},
		{"internal/cart/http.go", module + "/internal/platform/config", false},
		{"internal/auth/service.go", "net/http", true},
		{"internal/auth/service.go", module + "/internal/platform/web", false},
		{"internal/auth/middleware.go", module + "/internal/platform/web", true},
		{"internal/auth/identity.go", "net/http", false},
		{"internal/cart/service.go", "net/http", false},
		{"internal/cart/service_test.go", "database/sql", false},
		{"internal/cart/service.go", module + "/internal/platform/llm/anthropic", false},
		{"internal/cart/service_test.go", module + "/internal/cart", true},
		{"internal/cart/service_test.go", module + "/internal/user", false},
		{"internal/cart/service_test.go", module + "/internal/testdb", true},
		{"internal/cart/service.go", module + "/internal/testdb", false},
		{"internal/platform/web/page.go", module + "/internal/cart", false},
		{"internal/auth/jobs.go", module + "/internal/user", false},
		{"internal/app/app.go", module + "/internal/cart", true},
		{"internal/app/app.go", "example.org/sdk", false},
	} {
		if reason := importViolation(module, tt.file, tt.dep); (reason == "") != tt.allowed {
			t.Errorf("%s imports %s: reason %q, want allowed = %v", tt.file, tt.dep, reason, tt.allowed)
		}
	}
}

// TestArchitectureDriver checks the adapter boundary on each branch.
func TestArchitectureDriver(t *testing.T) {
	const module = "example.org/shop"
	if driverModule == "" {
		for _, dep := range []string{"database/sql", "database/sql/driver", "example.org/driver"} {
			if importViolation(module, "internal/platform/database/db.go", dep) == "" {
				t.Errorf("the core accepts %q", dep)
			}
		}
		return
	}
	for _, suffix := range []string{".go", "_test.go"} {
		for _, dep := range []string{driverModule, "database/sql", module + "/internal/platform/database"} {
			if importViolation(module, "internal/cart/service"+suffix, dep) == "" {
				t.Errorf("service%s accepts %s", suffix, dep)
			}
			if reason := importViolation(module, "internal/cart/"+driverPrefix+suffix, dep); reason != "" {
				t.Error(reason)
			}
		}
	}
}
