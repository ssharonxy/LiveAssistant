package main

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The use cases may consume the existing models but must not reach back
// into delivery adapters or open their own transports and files.
func TestBusinessImports(t *testing.T) {
	const module = "github.com/liveassistant/network-agent/"
	for _, name := range []string{"planning", "field", "monitor", "diagnosis", "fleet"} {
		files, e := filepath.Glob(filepath.Join("internal", name, "*.go"))
		if e != nil || len(files) == 0 {
			t.Fatal(name, e)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, e := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if e != nil {
				t.Fatal(e)
			}
			for _, imp := range f.Imports {
				p, e := strconv.Unquote(imp.Path.Value)
				if e != nil {
					t.Fatal(e)
				}
				switch p {
				case "os", "os/exec", "net/http", "net", "crypto/tls", "database/sql", module + "api", module + "internal/reporting", module + "storage":
					t.Errorf("%s imports %q: inject an adapter instead", path, p)
				}
			}
		}
	}
}
