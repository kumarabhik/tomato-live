// Package archtest enforces the layer rules of SYSTEM.md §2 on the real
// import graph: domain is pure, application does not reach adapters or
// transport, transport does not reach adapters.
package archtest

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const mod = "tomatolive/internal/"

// forbidden maps a layer prefix to the internal prefixes it may not import.
var forbidden = map[string][]string{
	"domain/":      {"application/", "infrastructure/", "transport/", "worker", "config", "jsonx", "testutil", "observability"},
	"application/": {"infrastructure/", "transport/", "worker", "config", "testutil", "observability"},
	"transport/":   {"infrastructure/", "worker", "testutil"},
	// observability is a leaf: it may be used by adapters, transport, worker
	// and the composition root, and depends on no internal package.
	"observability/": {"application/", "domain/", "infrastructure/", "transport/", "worker", "config", "simulator"},
}

// externalForbidden lists third-party/driver imports that must not appear in
// the pure layers (I/O belongs in adapters).
var externalForbidden = map[string][]string{
	"domain/":      {"github.com/jackc/pgx", "github.com/redis/go-redis", "net/http", "database/sql"},
	"application/": {"github.com/jackc/pgx", "github.com/redis/go-redis", "net/http", "database/sql"},
}

func TestLayerDependencies(t *testing.T) {
	root := ".."
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		checked++
		for layer, bad := range forbidden {
			if !strings.HasPrefix(rel, layer) {
				continue
			}
			for _, im := range f.Imports {
				p, _ := strconv.Unquote(im.Path.Value)
				for _, b := range bad {
					if strings.HasPrefix(p, mod+b) {
						t.Errorf("%s imports %s (layer %s must not depend on %s)", rel, p, layer, b)
					}
				}
				for _, b := range externalForbidden[layer] {
					if strings.HasPrefix(p, b) {
						t.Errorf("%s imports %s (no I/O drivers in %s)", rel, p, layer)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 30 {
		t.Fatalf("only %d files checked; walk root wrong?", checked)
	}
}
