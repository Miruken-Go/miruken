//go:build ignore

// Command major moves module paths to a major version suffix, such as /v2.
//
//	go run scripts/major.go -to 2 [-dep module/prefix]
//
// By default it renames the modules of this repository.  With -dep it renames
// the required modules under that prefix, to consume their new major version.
// It rewrites go.mod files and the quoted paths in Go source.  Review the
// result and commit it; the release fills in the real versions.
package main

import (
	"flag"
	"fmt"
	"go/scanner"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	majorSuffix  = regexp.MustCompile(`/v([2-9]|[1-9]\d+)$`)
	moduleLine   = regexp.MustCompile(`(?m)^module\s+(\S+)`)
	requireLine  = regexp.MustCompile(`^(\s*(?:require\s+)?)(\S+)(\s+)(v\S+)(.*)$`)
	quotedString = regexp.MustCompile(`"[^"\n]*"`)
)

func main() {
	to := flag.Int("to", 0, "major version to move to, 2 or later")
	dep := flag.String("dep", "", "rename required modules under this prefix instead")
	flag.Parse()
	if err := run(*to, *dep); err != nil {
		fmt.Fprintln(os.Stderr, "major:", err)
		os.Exit(1)
	}
}

func run(to int, dep string) error {
	if to < 2 {
		return fmt.Errorf("-to must be 2 or later; 0.x and 1.x paths have no suffix")
	}
	var mods, sources []string
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != "." && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor") {
				return filepath.SkipDir
			}
		} else if name == "go.mod" {
			mods = append(mods, path)
		} else if strings.HasSuffix(name, ".go") {
			sources = append(sources, path)
		}
		return nil
	})
	if err != nil {
		return err
	}

	renames, err := plan(mods, to, dep)
	if err != nil {
		return err
	}
	if len(renames) == 0 {
		fmt.Println("major: nothing to rename")
		return nil
	}
	old := longestFirst(renames)

	changed := 0
	for _, path := range slices.Concat(mods, sources) {
		before, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var after []byte
		if filepath.Base(path) == "go.mod" {
			after = goMod(before, renames, to)
		} else {
			after = goSource(before, old, renames)
		}
		if string(after) != string(before) {
			if err := os.WriteFile(path, after, 0o644); err != nil {
				return err
			}
			changed++
		}
	}
	if dep == "" {
		if err := workspace(mods, renames, to); err != nil {
			return err
		}
	}
	for _, path := range old {
		if renames[path] != path {
			fmt.Printf("major: %s -> %s\n", path, renames[path])
		}
	}
	fmt.Printf("major: changed %d files\n", changed)
	return nil
}

// workspace points the placeholder versions at the local modules in go.work,
// since they can't be resolved until released.
func workspace(mods []string, renames map[string]string, to int) error {
	if _, err := os.Stat("go.work"); err != nil {
		return nil
	}
	required := map[string]bool{}
	dirs := map[string]string{}
	for _, mod := range mods {
		content, err := os.ReadFile(mod)
		if err != nil {
			return err
		}
		if m := moduleLine.FindSubmatch(content); m != nil &&
			!strings.Contains(filepath.ToSlash(mod), "testdata/") {
			dirs[string(m[1])] = "./" + filepath.ToSlash(filepath.Dir(mod))
		}
		for line := range strings.Lines(string(content)) {
			if m := requireLine.FindStringSubmatch(strings.TrimRight(line, "\n")); m != nil {
				required[m[2]] = true
			}
		}
	}
	var args []string
	for old, renamed := range renames {
		if s := majorSuffix.FindStringSubmatch(old); s != nil && old != renamed {
			args = append(args, "-dropreplace="+old+"@v"+s[1]+".0.0")
		}
		if dir := dirs[renamed]; dir != "" && required[renamed] {
			args = append(args,
				"-replace="+renamed+"@v"+strconv.Itoa(to)+".0.0="+strings.TrimSuffix(dir, "."))
		}
	}
	if len(args) == 0 {
		return nil
	}
	slices.Sort(args)
	out, err := exec.Command("go", append([]string{"work", "edit"}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("go work edit: %v: %s", err, out)
	}
	return nil
}

// longestFirst orders paths so a nested module wins over the one containing it.
func longestFirst(renames map[string]string) []string {
	paths := slices.Collect(maps.Keys(renames))
	slices.SortFunc(paths, func(a, b string) int { return len(b) - len(a) })
	return paths
}

// plan maps each module path to be renamed to its new path.
func plan(mods []string, to int, dep string) (map[string]string, error) {
	renames := map[string]string{}
	add := func(path string) {
		// A path already moved maps to itself, so that the shorter path of
		// the module containing it can't claim its imports.
		renames[path] = majorSuffix.ReplaceAllString(path, "") + "/v" + strconv.Itoa(to)
	}
	for _, mod := range mods {
		content, err := os.ReadFile(mod)
		if err != nil {
			return nil, err
		}
		if dep == "" {
			// Fixture modules are not released, so keep their names.
			if strings.Contains(filepath.ToSlash(mod), "testdata/") {
				continue
			}
			if m := moduleLine.FindSubmatch(content); m != nil {
				add(string(m[1]))
			}
			continue
		}
		for line := range strings.Lines(string(content)) {
			if m := requireLine.FindStringSubmatch(strings.TrimRight(line, "\n")); m != nil {
				if m[2] == dep || strings.HasPrefix(m[2], dep+"/") {
					add(m[2])
				}
			}
		}
	}
	return renames, nil
}

func goMod(content []byte, renames map[string]string, to int) []byte {
	lines := strings.Split(string(content), "\n")
	required := map[string]bool{}
	for _, line := range lines {
		if m := requireLine.FindStringSubmatch(line); m != nil {
			required[m[2]] = true
		}
	}
	for i, line := range lines {
		// An old requirement beside its replacement is left for go mod tidy.
		if m := requireLine.FindStringSubmatch(line); m != nil &&
			renames[m[2]] != "" && !required[renames[m[2]]] {
			// A placeholder until the release requires the real version.
			lines[i] = m[1] + renames[m[2]] + m[3] + "v" + strconv.Itoa(to) + ".0.0" + m[5]
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 1 && (fields[0] == "module" || fields[0] == "replace") {
			if renamed := renames[fields[1]]; renamed != "" {
				lines[i] = strings.Replace(line, fields[1], renamed, 1)
			}
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

// goSource rewrites string literals, which covers imports and constants
// holding package paths, and leaves comments alone.
func goSource(src []byte, old []string, renames map[string]string) []byte {
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, src, nil, 0)

	var out []byte
	done := 0
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok != token.STRING {
			continue
		}
		value, err := strconv.Unquote(lit)
		if err != nil {
			continue
		}
		offset := file.Offset(pos)
		// A raw string may hold Go source with quoted imports.
		if lit[0] == '`' && strings.Contains(value, "\"") {
			if renamed := quoted(lit, old, renames); renamed != lit {
				out = append(out, src[done:offset]...)
				out = append(out, renamed...)
				done = offset + len(lit)
				continue
			}
		}
		for _, path := range old {
			rest, found := strings.CutPrefix(value, path)
			if !found || (rest != "" && rest[0] != '/' && rest[0] != '.') {
				continue
			}
			// Already carries the new suffix.
			if strings.HasPrefix(value, renames[path]) {
				break
			}
			out = append(out, src[done:offset]...)
			out = append(out, strconv.Quote(renames[path]+rest)...)
			done = offset + len(lit)
			break
		}
	}
	if done == 0 {
		return src
	}
	return append(out, src[done:]...)
}

// quoted renames the module paths that appear in quotes within text.
func quoted(text string, old []string, renames map[string]string) string {
	return quotedString.ReplaceAllStringFunc(text, func(match string) string {
		value := match[1 : len(match)-1]
		for _, path := range old {
			rest, found := strings.CutPrefix(value, path)
			if found && (rest == "" || rest[0] == '/' || rest[0] == '.') {
				if strings.HasPrefix(value, renames[path]) {
					return match
				}
				return `"` + renames[path] + rest + `"`
			}
		}
		return match
	})
}
