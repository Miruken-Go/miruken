package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// discoverFixture runs Discover on the fixture module outside any workspace.
func discoverFixture(t *testing.T, opts Options) *Result {
	t.Helper()
	dir, err := filepath.Abs("testdata/fixture")
	require.NoError(t, err)
	opts.Dir = dir
	opts.Env = []string{"GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off", "GOSUMDB=off"}
	res, err := Discover(&opts)
	require.NoError(t, err)
	return res
}

func names(f Feature) []string {
	out := make([]string, len(f.Types))
	for i, t := range f.Types {
		out[i] = t.Name
	}
	return out
}

func find(t *testing.T, res *Result, pkg string, test bool) Feature {
	t.Helper()
	for _, f := range res.Features {
		if f.Pkg == pkg && f.Test == test {
			return f
		}
	}
	t.Fatalf("no feature for package %s (test=%v)", pkg, test)
	return Feature{}
}

func reasons(f Feature, name string) string {
	for _, r := range f.Types {
		if r.Name == name {
			return strings.Join(r.Reasons, ",")
		}
	}
	return ""
}

func TestDiscover(t *testing.T) {
	res := discoverFixture(t, Options{Tests: true})

	t.Run("Production", func(t *testing.T) {
		f := find(t, res, "fixture", false)
		// Orphan (no signal, unreferenced), Skipped (ignored), Unmanaged
		// (NoConstructor only), Hello (message) and Box (generic) are absent.
		require.Equal(t, []string{
			"Audit", "Cache", "Clock", "ClockProvider", "Greet", "GreeterHandler",
			"Mailer", "OpenProvider", "Reporter", "Repository", "Stamp", "Starter",
		}, names(f))
	})

	t.Run("Signals", func(t *testing.T) {
		f := find(t, res, "fixture", false)
		require.Equal(t, "method:Hello", reasons(f, "GreeterHandler"))
		require.Equal(t, "method:Build", reasons(f, "OpenProvider"))
		require.Equal(t, "method:Report", reasons(f, "Reporter"))
		require.Equal(t, "method:ProvideClock", reasons(f, "ClockProvider"))
		require.Equal(t, "Constructor", reasons(f, "Repository"))
		require.Equal(t, "Bootstrap", reasons(f, "Starter"))
		require.Equal(t, "Filter", reasons(f, "Audit"))
		require.Equal(t, "func", reasons(f, "Greet"))
		require.Equal(t, "func", reasons(f, "Stamp"))
	})

	t.Run("Functions", func(t *testing.T) {
		f := find(t, res, "fixture", false)
		byName := map[string]bool{}
		for _, r := range f.Types {
			byName[r.Name] = r.Func
		}
		require.True(t, byName["Greet"])
		require.False(t, byName["GreeterHandler"])
		// ignored, unexported, not a spec and generic functions are absent
		for _, n := range []string{"Quiet", "helper", "Plain", "Generic"} {
			require.NotContains(t, byName, n)
		}
		// a function's dependencies are reached like a method's
		require.Equal(t, "reached from Greet", reasons(f, "Mailer"))
	})

	t.Run("Reachability", func(t *testing.T) {
		f := find(t, res, "fixture", false)
		require.Equal(t, "reached from GreeterHandler", reasons(f, "Clock"))
		// Cache is taken by GreeterHandler (as a slice) and by a handler
		// in another package; it is registered once, by its owner.
		require.Contains(t, reasons(f, "Cache"), "reached from ")
	})

	t.Run("OtherPackage", func(t *testing.T) {
		f := find(t, res, "other", false)
		require.Equal(t, []string{"ConsumerHandler"}, names(f))
	})

	t.Run("Tests", func(t *testing.T) {
		f := find(t, res, "fixture", true)
		// test seeds only pull in test types, never production ones
		require.Equal(t, []string{"Shout", "TestDep", "TestHandler"}, names(f))
		// the first registered dependent in declaration order is reported
		require.Equal(t, "reached from Shout", reasons(f, "TestDep"))
	})

	t.Run("DuplicateProviderWarning", func(t *testing.T) {
		require.Len(t, res.Warnings, 2)
		all := strings.Join(res.Warnings, "\n")
		require.Contains(t, all, "Clock is registered because GreeterHandler depends on it")
		require.Contains(t, all, "ClockProvider also provides it")
		// a provider function counts too
		require.Contains(t, all, "Mailer is registered because Greet depends on it")
		require.Contains(t, all, "Stamp also provides it")
		require.Contains(t, all, "//miruken:ignore")
	})
}

func TestDiscoverTestsOptional(t *testing.T) {
	res := discoverFixture(t, Options{})
	for _, f := range res.Features {
		require.False(t, f.Test)
	}
}

func TestDiscoverNoRecurse(t *testing.T) {
	dir, err := filepath.Abs("testdata/fixture/other")
	require.NoError(t, err)
	res, err := Discover(&Options{
		Dir: dir, NoRecurse: true,
		Env: []string{"GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off", "GOSUMDB=off"},
	})
	require.NoError(t, err)
	require.Len(t, res.Features, 1)
	require.Equal(t, "other", res.Features[0].Pkg)
}

func TestDiscoverUnexported(t *testing.T) {
	res := discoverFixture(t, Options{Unexported: true})
	f := find(t, res, "fixture", false)
	require.Equal(t, "func", reasons(f, "helper"))
}

func TestDiscoverSuffix(t *testing.T) {
	res := discoverFixture(t, Options{Suffixes: []string{"Orphan"}})
	f := find(t, res, "fixture", false)
	require.Equal(t, "suffix", reasons(f, "Orphan"))
}

// "+Name" meant "the default suffixes and Name" and must still register Name.
func TestDiscoverAdditionalSuffix(t *testing.T) {
	res := discoverFixture(t, Options{Suffixes: []string{"+Orphan"}})
	f := find(t, res, "fixture", false)
	require.Equal(t, "suffix", reasons(f, "Orphan"))
}

func TestSuffixPlusAloneAddsNothing(t *testing.T) {
	d := &discovery{opts: Options{Suffixes: []string{"+"}}}
	require.False(t, d.matchesSuffix("Orphan"))
}

func TestRender(t *testing.T) {
	data := render(Feature{Pkg: "p", Test: true, Types: []Registration{
		{Name: "A"}, {Name: "B"}, {Name: "Handle", Func: true},
	}})
	require.Equal(t, header+`

package p

import (
	"github.com/miruken-go/miruken/v2/setup"
)

var TestFeature setup.Feature = setup.FeatureFunc(func(setup *setup.Builder) error {
	setup.Specs(
		&A{},
		&B{},
		Handle,
	)
	return nil
})
`, string(data))
}
