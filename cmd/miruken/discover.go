package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Package paths of the framework abstractions the discovery rules recognize.
// They are strings, not imports, so the tool never depends on the framework
// version it generates code for.
const (
	mirukenPath = "github.com/miruken-go/miruken/v2"
	setupPath   = "github.com/miruken-go/miruken/v2/setup"
	ignoreTag   = "//miruken:ignore"
)

type (
	// Options controls discovery.
	Options struct {
		Dir        string   // directory whose feature files are produced
		NoRecurse  bool     // only Dir, not its sub-directories
		Tests      bool     // also produce feature_test.go files
		Unexported bool     // include unexported types
		Tags       string   // comma separated build tags
		Env        []string // extra environment for package loading
		Output     string   // feature file name without .go
	}

	// Registration is a type selected for a feature file and the reasons why.
	Registration struct {
		Name    string
		Func    bool // a function rather than a type
		Reasons []string
	}

	// Feature is the content of one generated feature file.
	Feature struct {
		Dir   string
		Pkg   string
		Test  bool
		Types []Registration
	}

	// Result is the outcome of discovery.
	Result struct {
		Features []Feature
		Warnings []string
	}
)

// Discover finds the types of the module containing opts.Dir that should be
// registered with the framework and groups them by package.
//
// Selection rules:
//  1. Intrinsic signals register a type: a callback-spec method, a
//     Constructor method, or implementing setup.Bootstrap or miruken.Filter.
//  2. A type without an intrinsic signal is registered when a registered type
//     of the same module depends on it (reachability).
//  3. A type documented with //miruken:ignore is never registered.
//  4. A warning is reported when a type registered by reachability is also
//     provided by another registered type.
//
// Types are only registered by the module that defines them, so reachability
// never crosses a module boundary. Test files are analyzed separately:
// registered test types only pull in other test types.
func Discover(opts *Options) (*Result, error) {
	dir, err := filepath.Abs(opts.Dir)
	if err != nil {
		return nil, err
	}
	if info, statErr := os.Stat(dir); statErr != nil {
		return nil, statErr
	} else if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	root, err := moduleRoot(dir)
	if err != nil {
		return nil, err
	}
	cfg := &packages.Config{
		Dir:   root,
		Env:   append(os.Environ(), opts.Env...),
		Tests: true,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports |
			packages.NeedDeps | packages.NeedModule,
	}
	if opts.Tags != "" {
		cfg.BuildFlags = []string{"-tags=" + opts.Tags}
	}
	roots, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, err
	}
	warnings, err := loadErrors(roots)
	if err != nil {
		return nil, err
	}
	d := &discovery{opts: *opts, all: make(map[string]*packages.Package)}
	packages.Visit(roots, nil, func(p *packages.Package) {
		// prefer the plain package over its test variant
		if _, dup := d.all[p.PkgPath]; !dup || !strings.Contains(p.ID, "[") {
			d.all[p.PkgPath] = p
		}
	})
	// Bootstrap is found among the loaded packages, so a module in which no
	// package imports setup cannot be checked and such a type is not detected
	// by this signal.  This is deliberate: a shape-based fallback was judged
	// not worth the ambiguity.
	d.bootstrap = d.iface(setupPath, "Bootstrap")
	d.filter = d.iface(mirukenPath, "Filter")
	d.callback = d.iface(mirukenPath, "Callback")
	if d.callback == nil {
		// module does not use the framework
		return &Result{Warnings: warnings}, nil
	}
	d.collect(roots)
	d.analyze()
	d.reach()
	res := d.result(dir)
	res.Features = append(res.Features, d.emptied(roots, dir, res.Features)...)
	res.Warnings = append(warnings, res.Warnings...)
	return res, nil
}

func moduleRoot(dir string) (string, error) {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d, nil
		}
		if d == filepath.Dir(d) {
			return "", fmt.Errorf("no go.mod found at or above %s", dir)
		}
	}
}

type (
	// candidate is a struct type or function that may be registered.
	candidate struct {
		name     string
		pkg      *packages.Package
		named    *types.Named // nil for a function
		fn       *types.Func  // nil for a type
		test     bool
		reasons  []string
		reached  bool           // registered by reachability
		from     string         // type that reached it
		deps     []*types.Named // types it depends on
		provides []*types.Named // types its provider methods return
	}

	candKey struct {
		pkg  string
		test bool
		name string
	}

	discovery struct {
		opts                        Options
		all                         map[string]*packages.Package
		callback, filter, bootstrap *types.Interface
		cands                       map[candKey]*candidate
		order                       []candKey
		ignored                     map[*packages.Package]map[string]bool
	}
)

func (d *discovery) iface(path, name string) *types.Interface {
	if p, ok := d.all[path]; ok && p.Types != nil {
		if o := p.Types.Scope().Lookup(name); o != nil {
			i, _ := o.Type().Underlying().(*types.Interface)
			return i
		}
	}
	return nil
}

// collect gathers the candidate struct types of the main module.
func (d *discovery) collect(roots []*packages.Package) {
	d.cands = make(map[candKey]*candidate)
	d.ignored = make(map[*packages.Package]map[string]bool)
	for _, p := range roots {
		if p.Module == nil || !p.Module.Main || p.Types == nil ||
			strings.HasSuffix(p.PkgPath, ".test") {
			continue
		}
		variant := strings.Contains(p.ID, "[")
		scope := p.Types.Scope()
		for _, name := range scope.Names() {
			if !d.opts.Unexported && !ast.IsExported(name) {
				continue
			}
			c := newCandidate(p, name, scope.Lookup(name))
			if c == nil {
				continue
			}
			if variant && !c.test {
				continue // declared by the plain package
			}
			if d.isIgnored(p, name) {
				continue
			}
			key := candKey{p.PkgPath, c.test, name}
			if _, dup := d.cands[key]; !dup {
				d.cands[key] = c
				d.order = append(d.order, key)
			}
		}
	}
}

// newCandidate returns obj as a candidate if it is a concrete struct type or
// a function taking parameters, and nil otherwise.
func newCandidate(p *packages.Package, name string, obj types.Object) *candidate {
	switch obj := obj.(type) {
	case *types.TypeName:
		if obj.IsAlias() {
			return nil
		}
		named, ok := obj.Type().(*types.Named)
		if !ok || named.TypeParams().Len() > 0 {
			return nil
		}
		if _, ok := named.Underlying().(*types.Struct); !ok {
			return nil
		}
		return &candidate{name: name, pkg: p, named: named, test: isTestFile(p, obj)}
	case *types.Func:
		sig := obj.Type().(*types.Signature)
		if sig.TypeParams().Len() > 0 || sig.Params().Len() == 0 {
			return nil // generic functions cannot be referenced uninstantiated
		}
		return &candidate{name: name, pkg: p, fn: obj, test: isTestFile(p, obj)}
	default:
		return nil
	}
}

// pos is the declaration position of the candidate.
func (c *candidate) pos() token.Pos {
	if c.fn != nil {
		return c.fn.Pos()
	}
	return c.named.Obj().Pos()
}

func isTestFile(p *packages.Package, obj types.Object) bool {
	return strings.HasSuffix(p.Fset.Position(obj.Pos()).Filename, "_test.go")
}

// isIgnored reports if the type or function is documented with //miruken:ignore.
func (d *discovery) isIgnored(p *packages.Package, name string) bool {
	names, ok := d.ignored[p]
	if !ok {
		names = make(map[string]bool)
		for _, f := range p.Syntax {
			for _, decl := range f.Decls {
				if fd, ok := decl.(*ast.FuncDecl); ok {
					if fd.Recv == nil && hasIgnore(fd.Doc) {
						names[fd.Name.Name] = true
					}
					continue
				}
				gd, ok := decl.(*ast.GenDecl)
				if !ok {
					continue
				}
				for _, sp := range gd.Specs {
					ts, ok := sp.(*ast.TypeSpec)
					if !ok {
						continue
					}
					if hasIgnore(ts.Doc) || (len(gd.Specs) == 1 && hasIgnore(gd.Doc)) {
						names[ts.Name.Name] = true
					}
				}
			}
		}
		d.ignored[p] = names
	}
	return names[name]
}

func hasIgnore(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	return slices.ContainsFunc(doc.List, func(c *ast.Comment) bool {
		return strings.TrimSpace(c.Text) == ignoreTag
	})
}

// analyze computes the intrinsic signals and dependencies of each candidate.
func (d *discovery) analyze() {
	for _, key := range d.order {
		c := d.cands[key]
		if c.fn != nil {
			if ok, deps, provides := d.bindSig(c.fn.Type().(*types.Signature)); ok {
				c.reasons, c.deps, c.provides = []string{"func"}, deps, provides
			}
		} else {
			c.reasons, c.deps, c.provides = d.signals(c.named)
		}
	}
}

// signals inspects the method set of *T.
func (d *discovery) signals(n *types.Named) (
	reasons []string, deps, provides []*types.Named,
) {
	ptr := types.NewPointer(n)
	for sel := range types.NewMethodSet(ptr).Methods() {
		fn, ok := sel.Obj().(*types.Func)
		if !ok {
			continue
		}
		sig := fn.Type().(*types.Signature)
		switch fn.Name() {
		case "NoConstructor":
			continue
		case "Constructor":
			reasons = append(reasons, "Constructor")
			deps = append(deps, paramTypes(sig, 0)...)
			continue
		}
		if ok, d2, p2 := d.bindSig(sig); ok {
			reasons = append(reasons, "method:"+fn.Name())
			deps = append(deps, d2...)
			provides = append(provides, p2...)
		} else if strings.HasPrefix(fn.Name(), "Init") {
			deps = append(deps, paramTypes(sig, 0)...)
		}
	}
	if d.bootstrap != nil && types.Implements(ptr, d.bootstrap) {
		reasons = append(reasons, "Bootstrap")
	}
	if d.filter != nil && types.Implements(ptr, d.filter) {
		reasons = append(reasons, "Filter")
	}
	return
}

// bindSig analyzes a signature whose first parameter is a callback spec.
// It reports whether it is one and the types it depends on and provides.
// Methods (receiver excluded) and functions are analyzed identically.
func (d *discovery) bindSig(sig *types.Signature) (ok bool, deps, provides []*types.Named) {
	if sig.Params().Len() == 0 {
		return
	}
	spec := d.specOf(sig.Params().At(0).Type())
	if !spec.isSpecStruct && len(spec.callbacks) == 0 {
		return
	}
	callbacks := spec.callbacks
	if spec.isSpecStruct { // callbacks may follow the spec argument
		for i := 1; i < sig.Params().Len(); i++ {
			if cb := d.callbackName(sig.Params().At(i).Type()); cb != "" {
				callbacks = append(callbacks, cb)
			}
		}
	}
	if len(callbacks) == 0 {
		return
	}
	deps = append(deps, spec.filters...)
	start, provider := 1, false
	for _, cb := range callbacks {
		if cb == mirukenPath+".Provides" {
			provider = true
		} else {
			start = 2 // the callback source precedes the dependencies
		}
	}
	if provider {
		for r := range sig.Results().Variables() {
			provides = append(provides, namedStructs(r.Type())...)
		}
	}
	for i := start; i < sig.Params().Len(); i++ {
		pt := sig.Params().At(i).Type()
		if d.callbackName(pt) == "" {
			deps = append(deps, namedStructs(pt)...)
		}
	}
	return true, deps, provides
}

func paramTypes(sig *types.Signature, from int) (out []*types.Named) {
	for i := from; i < sig.Params().Len(); i++ {
		out = append(out, namedStructs(sig.Params().At(i).Type())...)
	}
	return
}

type specInfo struct {
	isSpecStruct bool // anonymous (or binding group) struct pointer
	callbacks    []string
	filters      []*types.Named
}

// specOf classifies the first argument after the receiver.
func (d *discovery) specOf(t types.Type) (spec specInfo) {
	if p, ok := t.(*types.Pointer); ok {
		at := types.Unalias(p.Elem())
		if st, ok := at.Underlying().(*types.Struct); ok {
			if _, named := at.(*types.Named); !named || definesBindingGroup(at) {
				d.specFields(st, &spec)
				spec.isSpecStruct = true
				return
			}
		}
	}
	if cb := d.callbackName(t); cb != "" {
		spec.callbacks = []string{cb}
	}
	return
}

// specFields mirrors the runtime's parseStruct: binding groups are
// flattened, fields implementing Callback are policies and fields
// implementing Filter are filters.
func (d *discovery) specFields(st *types.Struct, spec *specInfo) {
	for f := range st.Fields() {
		ft := f.Type()
		if isBindingGroupMarker(ft) {
			continue
		}
		if s, ok := ft.Underlying().(*types.Struct); ok && definesBindingGroup(ft) {
			d.specFields(s, spec)
			continue
		}
		if cb := d.callbackName(ft); cb != "" {
			spec.callbacks = append(spec.callbacks, cb)
		} else if d.filter != nil && !isInterface(ft) &&
			(types.Implements(ft, d.filter) || types.Implements(types.NewPointer(ft), d.filter)) {
			spec.filters = append(spec.filters, namedStructs(ft)...)
		}
	}
}

// callbackName returns the qualified name of the callback type when t (or a
// pointer to it) implements miruken.Callback, otherwise "".
func (d *discovery) callbackName(t types.Type) string {
	if isInterface(t) {
		return ""
	}
	var base types.Type
	switch {
	case types.Implements(t, d.callback):
		base = derefType(t)
	case types.Implements(types.NewPointer(t), d.callback):
		base = t
	default:
		return ""
	}
	if n, ok := types.Unalias(base).(*types.Named); ok && n.Obj().Pkg() != nil {
		return n.Obj().Pkg().Path() + "." + n.Obj().Name()
	}
	return "callback"
}

func isInterface(t types.Type) bool {
	_, ok := t.Underlying().(*types.Interface)
	return ok
}

func derefType(t types.Type) types.Type {
	if p, ok := t.(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

func isBindingGroupMarker(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Name() == "BindingGroup" &&
		n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == mirukenPath
}

func definesBindingGroup(t types.Type) bool {
	for sel := range types.NewMethodSet(t).Methods() {
		if sel.Obj().Name() == "DefinesBindingGroup" {
			return true
		}
	}
	return false
}

// namedStructs unwraps pointers, slices, arrays and generic type arguments
// (e.g. *promise.Promise[*Foo]) to the named struct types they refer to.
func namedStructs(t types.Type) []*types.Named {
	switch x := types.Unalias(t).(type) {
	case *types.Pointer:
		return namedStructs(x.Elem())
	case *types.Slice:
		return namedStructs(x.Elem())
	case *types.Array:
		return namedStructs(x.Elem())
	case *types.Named:
		if args := x.TypeArgs(); args.Len() > 0 {
			var out []*types.Named
			for a := range args.Types() {
				out = append(out, namedStructs(a)...)
			}
			return out
		}
		if _, ok := x.Underlying().(*types.Struct); ok {
			return []*types.Named{x}
		}
	}
	return nil
}

// reach registers types depended on by registered types (rule 2).
func (d *discovery) reach() {
	byName := make(map[string]candKey, len(d.order))
	for _, key := range d.order {
		byName[key.pkg+"."+key.name] = key
	}
	registered := func(c *candidate) bool { return len(c.reasons) > 0 || c.reached }
	for changed := true; changed; {
		changed = false
		for _, key := range d.order {
			c := d.cands[key]
			if !registered(c) {
				continue
			}
			for _, dep := range c.deps {
				if dep.Obj().Pkg() == nil {
					continue
				}
				tk, ok := byName[dep.Obj().Pkg().Path()+"."+dep.Obj().Name()]
				if !ok {
					continue
				}
				tc := d.cands[tk]
				// production types never pull in test types and vice versa
				if tc.test != c.test || registered(tc) {
					continue
				}
				tc.reached, tc.from = true, c.name
				changed = true
			}
		}
	}
}

// result groups registrations by directory and package, then checks rule 4.
func (d *discovery) result(dir string) *Result {
	res := &Result{}
	type group struct {
		dir, pkg string
		test     bool
	}
	groups := make(map[group]*Feature)
	pkgs := make(map[group]*packages.Package)
	var keys []group
	for _, key := range d.order {
		c := d.cands[key]
		if len(c.reasons) == 0 && !c.reached {
			continue
		}
		cdir := filepath.Dir(c.pkg.Fset.Position(c.pos()).Filename)
		if !within(dir, cdir, d.opts.NoRecurse) {
			continue
		}
		g := group{cdir, c.pkg.Name, c.test}
		f := groups[g]
		if f == nil {
			f = &Feature{Dir: cdir, Pkg: c.pkg.Name, Test: c.test}
			groups[g] = f
			pkgs[g] = c.pkg
			keys = append(keys, g)
		}
		reasons := c.reasons
		if c.reached {
			reasons = []string{"reached from " + c.from}
		}
		f.Types = append(f.Types, Registration{c.name, c.fn != nil, reasons})
	}
	for _, g := range keys {
		f := groups[g]
		if f.Test && !d.opts.Tests {
			continue
		}
		if file := d.declaresFeature(pkgs[g], g.test); file != "" {
			res.Warnings = append(res.Warnings, fmt.Sprintf(
				"%s already declares the feature variable, so no feature file is written for package %s",
				file, f.Pkg))
			continue
		}
		sort.Slice(f.Types, func(i, j int) bool { return f.Types[i].Name < f.Types[j].Name })
		res.Features = append(res.Features, *f)
	}
	sort.Slice(res.Features, func(i, j int) bool {
		a, b := res.Features[i], res.Features[j]
		if a.Dir != b.Dir {
			return a.Dir < b.Dir
		}
		return !a.Test && b.Test
	})
	res.Warnings = append(res.Warnings, d.duplicateProviders(dir)...)
	return res
}

func within(dir, target string, noRecurse bool) bool {
	if noRecurse {
		return dir == target
	}
	rel, err := filepath.Rel(dir, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// duplicateProviders implements rule 4: a type registered only because it is
// a dependency also gets an implicit provider, which silently adds another
// result to any ResolveAll of the type when something else provides it too.
func (d *discovery) duplicateProviders(dir string) (warnings []string) {
	for _, key := range d.order {
		c := d.cands[key]
		if !c.reached ||
			!within(dir, filepath.Dir(c.pkg.Fset.Position(c.pos()).Filename), d.opts.NoRecurse) {
			continue
		}
		for _, okey := range d.order {
			o := d.cands[okey]
			if o == c || o.test != c.test || (len(o.reasons) == 0 && !o.reached) {
				continue
			}
			if slices.ContainsFunc(o.provides, func(n *types.Named) bool { return n == c.named }) {
				warnings = append(warnings, fmt.Sprintf(
					"%s is registered because %s depends on it, but %s also provides it; "+
						"add %s to %s if the extra provider is unintended",
					c.name, c.from, o.name, ignoreTag, c.name))
				break
			}
		}
	}
	return
}

// loadErrors rejects a module which cannot be read and reports type errors,
// which may hide types.  Errors in generated files are expected, since they
// may still refer to types which no longer exist.
func loadErrors(roots []*packages.Package) (warnings []string, err error) {
	seen := make(map[string]bool)
	for _, p := range roots {
		for _, e := range p.Errors {
			file, _, _ := strings.Cut(e.Pos, ":")
			if _, ok := generatedPackage(file); ok || seen[e.Error()] {
				continue
			}
			seen[e.Error()] = true
			if e.Kind != packages.TypeError {
				return nil, e
			}
			warnings = append(warnings,
				fmt.Sprintf("types may be missed because of %s", e.Error()))
		}
	}
	return warnings, nil
}

// generatedPackage returns the package of a file written by this tool.
func generatedPackage(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil || !generated(data) {
		return "", false
	}
	f, err := parser.ParseFile(token.NewFileSet(), path, data, parser.PackageClauseOnly)
	if err != nil {
		return "", false
	}
	return f.Name.Name, true
}

// emptied returns an empty Feature for each generated file whose package no
// longer has types to register, so it does not keep registering old ones.
func (d *discovery) emptied(
	roots []*packages.Package,
	dir string,
	features []Feature,
) (out []Feature) {
	type slot struct {
		dir  string
		test bool
	}
	done := make(map[slot]bool)
	for _, f := range features {
		done[slot{f.Dir, f.Test}] = true
	}
	output := d.opts.Output
	if output == "" {
		output = "feature"
	}
	for _, p := range roots {
		if p.Module == nil || !p.Module.Main {
			continue
		}
		for _, file := range p.GoFiles {
			pdir := filepath.Dir(file)
			var test bool
			switch filepath.Base(file) {
			case output + ".go":
			case output + "_test.go":
				test = true
			default:
				continue
			}
			s := slot{pdir, test}
			if done[s] || (test && !d.opts.Tests) || !within(dir, pdir, d.opts.NoRecurse) {
				continue
			}
			if pkg, ok := generatedPackage(file); ok {
				done[s] = true
				out = append(out, Feature{Dir: pdir, Pkg: pkg, Test: test})
			}
		}
	}
	return
}

// declaresFeature returns the file, other than one the tool writes, which
// already declares the variable a generated file would.
func (d *discovery) declaresFeature(p *packages.Package, test bool) string {
	output := d.opts.Output
	if output == "" {
		output = "feature"
	}
	name, files := "Feature", []string{output + ".go"}
	if test {
		name, files = "TestFeature", []string{output + "_test.go", output + "_ext_test.go"}
	}
	obj := p.Types.Scope().Lookup(name)
	if obj == nil {
		return ""
	}
	file := p.Fset.Position(obj.Pos()).Filename
	// A hand written file of the same name is skipped when writing.
	if _, ok := generatedPackage(file); ok || slices.Contains(files, filepath.Base(file)) {
		return ""
	}
	return file
}
