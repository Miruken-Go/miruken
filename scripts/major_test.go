//go:build ignore

package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const root = "github.com/o/r"

func renames() (map[string]string, []string) {
	return map[string]string{
		root:          root + "/v2",
		root + "/sub": root + "/sub/v2",
	}, []string{root + "/sub", root}
}

func TestGoSource(t *testing.T) {
	names, old := renames()
	src := "package p\n" +
		"// \"github.com/o/r\" in a comment stays\n" +
		"import (\n\t\"github.com/o/r\"\n\t\"github.com/o/r/pkg\"\n\t\"github.com/o/r/sub/x\"\n\t\"github.com/o/rest\"\n)\n" +
		"const id = \"github.com/o/r.Type\"\n" +
		"const gen = `import \"github.com/o/r/setup\"`\n"
	want := "package p\n" +
		"// \"github.com/o/r\" in a comment stays\n" +
		"import (\n\t\"github.com/o/r/v2\"\n\t\"github.com/o/r/v2/pkg\"\n\t\"github.com/o/r/sub/v2/x\"\n\t\"github.com/o/rest\"\n)\n" +
		"const id = \"github.com/o/r/v2.Type\"\n" +
		"const gen = `import \"github.com/o/r/v2/setup\"`\n"

	got := goSource([]byte(src), old, names)
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := goSource(got, old, names); string(again) != want {
		t.Fatalf("renaming twice changed the result:\n%s", again)
	}
}

func TestGoMod(t *testing.T) {
	names, _ := renames()
	src := "module github.com/o/r/sub\n\nrequire github.com/o/r v0.3.0\n\n" +
		"require (\n\tgithub.com/o/r v0.3.0 // indirect\n\tgithub.com/o/rest v1.0.0\n)\n\n" +
		"replace github.com/o/r => ../\n"
	want := "module github.com/o/r/sub/v2\n\nrequire github.com/o/r/v2 v2.0.0\n\n" +
		"require (\n\tgithub.com/o/r/v2 v2.0.0 // indirect\n\tgithub.com/o/rest v1.0.0\n)\n\n" +
		"replace github.com/o/r/v2 => ../\n"
	if got := goMod([]byte(src), names, 2); string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Go forbids this once paths carry a major version, so it would only surface
// when moving to 2.0.0.
func TestNestedModulesKeepOutOfRootInternal(t *testing.T) {
	const internal = `"github.com/miruken-go/miruken/internal`
	nested := map[string]bool{}
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "go.mod" && filepath.Dir(path) != ".." &&
			!strings.Contains(filepath.ToSlash(path), "testdata/") {
			nested[filepath.Dir(path)] = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for dir := range nested {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err == nil && strings.Contains(string(src), internal) {
				t.Errorf("%s imports the root module's internal package", path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// An old requirement can linger, indirectly, beside modules already moved.
func TestDepLeavesMovedModulesAlone(t *testing.T) {
	mod := filepath.Join(t.TempDir(), "go.mod")
	before := "module m\n\nrequire (\n" +
		"\tgithub.com/o/r v0.3.0 // indirect\n" +
		"\tgithub.com/o/r/sub/v2 v2.0.0\n" +
		"\tgithub.com/o/r/v2 v2.0.0\n)\n"
	if err := os.WriteFile(mod, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	names, err := plan([]string{mod}, 2, root)
	if err != nil {
		t.Fatal(err)
	}

	src := "package p\n\nimport (\n\t\"github.com/o/r/sub/v2/x\"\n\t\"github.com/o/r/v2/pkg\"\n)\n"
	if got := goSource([]byte(src), longestFirst(names), names); string(got) != src {
		t.Fatalf("moved imports changed:\n%s", got)
	}
	if got := goMod([]byte(before), names, 2); string(got) != before {
		t.Fatalf("go.mod changed:\n%s", got)
	}
}
