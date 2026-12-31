package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const handlerSrc = `package %s

import "github.com/miruken-go/miruken/v2/handles"

type %s struct{}

func (h *%s) Handle(_ *handles.It, _ int) {}
`

// module creates a throwaway module using the local framework.
func module(t *testing.T, files map[string]string) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	require.NoError(t, err)
	mod, err := os.ReadFile("testdata/fixture/go.mod")
	require.NoError(t, err)
	sum, err := os.ReadFile("testdata/fixture/go.sum")
	require.NoError(t, err)
	files["go.mod"] = strings.Replace(string(mod), "=> ../../../..", "=> "+root, 1)
	files["go.sum"] = string(sum)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	return dir
}

func handler(pkg, name string) string {
	return fmt.Sprintf(handlerSrc, pkg, name, name)
}

func generate(t *testing.T, dir string) (*Result, error) {
	t.Helper()
	res, err := Discover(&Options{
		Dir:   dir,
		Tests: true,
		Env:   []string{"GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off", "GOSUMDB=off"},
	})
	if err == nil {
		require.NoError(t, write(res.Features, "feature", true, false))
	}
	return res, err
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	require.NoError(t, err)
	return string(data)
}

func TestSyntaxErrorFails(t *testing.T) {
	dir := module(t, map[string]string{
		"a.go": handler("app", "A"),
		"b.go": "package app\n\nfunc broken( {\n",
	})
	_, err := generate(t, dir)
	require.Error(t, err)
}

func TestTypeErrorWarns(t *testing.T) {
	dir := module(t, map[string]string{
		"a.go": handler("app", "A"),
		"b.go": "package app\n\nvar x int = \"s\"\n",
	})
	res, err := generate(t, dir)
	require.NoError(t, err)
	require.Len(t, res.Warnings, 1)
	require.Contains(t, read(t, dir, "feature.go"), "&A{}")
}

func TestRemovedTypesLeaveEmptyFeature(t *testing.T) {
	dir := module(t, map[string]string{"a.go": handler("app", "A")})
	_, err := generate(t, dir)
	require.NoError(t, err)
	// The generated file now refers to a type which does not exist.
	require.NoError(t, os.WriteFile(
		filepath.Join(dir, "a.go"), []byte("package app\n"), 0o600))
	res, err := generate(t, dir)
	require.NoError(t, err)
	require.Empty(t, res.Warnings)
	require.NotContains(t, read(t, dir, "feature.go"), "&A{}")
}

func TestBothTestPackages(t *testing.T) {
	dir := module(t, map[string]string{
		"a.go":       handler("app", "A"),
		"in_test.go": handler("app", "In"),
		"ex_test.go": handler("app_test", "Ex"),
	})
	_, err := generate(t, dir)
	require.NoError(t, err)
	require.Contains(t, read(t, dir, "feature_test.go"), "&In{}")
	require.Contains(t, read(t, dir, "feature_ext_test.go"), "&Ex{}")

	require.NoError(t, os.Remove(filepath.Join(dir, "in_test.go")))
	res, err := generate(t, dir)
	require.NoError(t, err)
	require.Empty(t, res.Warnings)
	require.Contains(t, read(t, dir, "feature_test.go"), "&Ex{}")
	require.NoFileExists(t, filepath.Join(dir, "feature_ext_test.go"))
}

func TestMissingDirectoryFails(t *testing.T) {
	_, err := Discover(&Options{Dir: "testdata/nope"})
	require.Error(t, err)
}
