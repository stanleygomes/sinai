// Package arch checks what no compiler checks: who may import whom, where a
// password may be opened, and how big things get.
package arch

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/stanleygomes/sinai/internal/"

// allowed: a package may import only these ones of ours, and these ones of
// others. The first prefix that matches decides.
var allowed = []struct {
	pkg    string
	ours   []string
	others []string
}{
	{"domain", nil, nil},
	{"kit/", nil, nil},
	{"core", []string{"core", "domain", "kit/"}, nil},
	{"engine/all", []string{"engine", "engine/"}, nil},
	{"engine/sqltext", []string{"domain"}, nil},
	{"engine/sqldb", []string{"domain", "engine", "kit/"}, nil},
	{"engine/postgres", engineMay, []string{"github.com/jackc/pgx/v5"}},
	{"engine/mysql", engineMay, []string{"github.com/go-sql-driver/mysql"}},
	{"engine/sqlserver", engineMay, []string{"github.com/microsoft/go-mssqldb"}},
	{"engine/oracle", engineMay, []string{"github.com/sijms/go-ora/v3"}},
	{"engine/sqlite", engineMay, []string{"modernc.org/sqlite"}},
	{"engine/mongodb", engineMay, []string{"go.mongodb.org/mongo-driver/v2"}},
	{"engine/redis", engineMay, []string{"github.com/redis/go-redis/v9"}},
	{"engine", []string{"domain"}, nil},
	{"disk", nil, nil},
	{"vault", []string{"domain", "disk"}, nil},
	{"store", []string{"core/approval", "core/catalog", "disk"}, nil},
	{"audit", []string{"core", "disk", "kit/"}, nil},
	{"tunnel", []string{"domain"}, []string{"golang.org/x/crypto/ssh"}},
	{"system", []string{"core", "domain"}, []string{"golang.org/x/sys/unix"}},
	{"api/wire", []string{"domain"}, nil},
	{"api/client", []string{"api/wire", "domain"}, nil},
	{"api/server", []string{"api/wire", "audit", "core", "domain", "system", "tunnel"}, nil},
	{"cli/look", []string{"kit/"}, []string{"charm.land/lipgloss/v2", "github.com/charmbracelet/colorprofile"}},
	{"cli", []string{"api/client", "api/wire", "audit", "cli/look", "core", "domain", "kit/"}, []string{"golang.org/x/crypto/ssh"}},
	{"mcp", []string{"api/client", "api/wire", "domain"}, []string{"github.com/modelcontextprotocol/go-sdk"}},
	{"app", []string{""}, []string{"golang.org/x/term"}},
}

var engineMay = []string{"domain", "engine", "engine/sqldb", "engine/sqltext", "kit/"}

// source is a file of internal/, parsed.
type source struct {
	path, pkg string
	file      *ast.File
	set       *token.FileSet
}

func sources(t *testing.T) []source {
	t.Helper()
	root := filepath.Join("..", "..", "internal")
	var out []source
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		out = append(out, source{path, rel, file, set})
		return err
	})
	if err != nil || len(out) < 30 {
		t.Fatalf("%d files, %v", len(out), err)
	}
	return out
}

func matches(name string, list []string) bool {
	return slices.ContainsFunc(list, func(may string) bool {
		return name == may || may == "" || strings.HasSuffix(may, "/") && strings.HasPrefix(name, may) || may == "core" && strings.HasPrefix(name, "core/")
	})
}

func TestImports(t *testing.T) {
	for _, s := range sources(t) {
		at := slices.IndexFunc(allowed, func(a struct {
			pkg          string
			ours, others []string
		}) bool {
			return s.pkg == a.pkg || strings.HasPrefix(s.pkg, strings.TrimSuffix(a.pkg, "/")+"/")
		})
		if at < 0 {
			t.Errorf("%s: the package %s is not in the table", s.path, s.pkg)
			continue
		}
		for _, i := range s.file.Imports {
			path, _ := strconv.Unquote(i.Path.Value)
			first, _, _ := strings.Cut(path, "/")
			switch name, ours := strings.CutPrefix(path, module); {
			case ours && name != s.pkg && !matches(name, allowed[at].ours):
				t.Errorf("%s: %s may not import %s", s.path, s.pkg, name)
			case !ours && strings.Contains(first, ".") &&
				!slices.ContainsFunc(allowed[at].others, func(o string) bool { return path == o || strings.HasPrefix(path, o+"/") }):
				t.Errorf("%s: %s may not import %s", s.path, s.pkg, path)
			}
		}
	}
}

// A password is opened only by who logs in or seals it.
func TestReveal(t *testing.T) {
	may := []string{"domain", "vault", "tunnel", "app", "engine/postgres", "engine/mysql", "engine/sqlserver", "engine/oracle", "engine/mongodb", "engine/redis"}
	for _, s := range sources(t) {
		ast.Inspect(s.file, func(n ast.Node) bool {
			if call, ok := n.(*ast.SelectorExpr); ok && call.Sel.Name == "Reveal" && !slices.Contains(may, s.pkg) {
				t.Errorf("%s opens a password", s.set.Position(call.Pos()))
			}
			return true
		})
	}
}

// Outside engine/, a database is only named in texts for people (the
// documentation of the command line).
func TestNoEngineNames(t *testing.T) {
	names := regexp.MustCompile(`(?i)^"(postgres|mysql|mariadb|sqlserver|oracle|sqlite|mongodb|redis)"$`)
	for _, s := range sources(t) {
		if strings.HasPrefix(s.pkg, "engine") {
			continue
		}
		ast.Inspect(s.file, func(n ast.Node) bool {
			if text, ok := n.(*ast.BasicLit); ok && names.MatchString(text.Value) {
				t.Errorf("%s names a database: ask its Spec", s.set.Position(text.Pos()))
			}
			return true
		})
	}
}

func TestSizes(t *testing.T) {
	for _, s := range sources(t) {
		if n := s.set.Position(s.file.End()).Line; n > 400 {
			t.Errorf("%s has %d lines, the limit is 400", s.path, n)
		}
		if s.pkg == "cli" && strings.HasSuffix(s.path, "commands.go") {
			continue // a table, not logic
		}
		for _, d := range s.file.Decls {
			if f, ok := d.(*ast.FuncDecl); ok {
				from, to := s.set.Position(f.Pos()).Line, s.set.Position(f.End()).Line
				if to-from+1 > 60 {
					t.Errorf("%s: %s has %d lines, the limit is 60", s.path, f.Name.Name, to-from+1)
				}
			}
		}
	}
}

// Every exported name says what it is.
func TestDocumented(t *testing.T) {
	for _, s := range sources(t) {
		for _, d := range s.file.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Name.IsExported() && d.Doc == nil && !method(d) {
					t.Errorf("%s: %s has no comment", s.path, d.Name.Name)
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name.IsExported() && d.Doc == nil && ts.Doc == nil {
						t.Errorf("%s: %s has no comment", s.path, ts.Name.Name)
					}
				}
			}
		}
	}
}

// method: those of a type that is not exported follow an interface that is
// documented where it is declared.
func method(f *ast.FuncDecl) bool {
	if f.Recv == nil {
		return false
	}
	kind := f.Recv.List[0].Type
	if star, ok := kind.(*ast.StarExpr); ok {
		kind = star.X
	}
	name, ok := kind.(*ast.Ident)
	return ok && !name.IsExported()
}
