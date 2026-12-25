# Annotation analyzer (`go vet` for miruken annotations)

| | |
|---|---|
| **Status** | Draft. Nothing implemented. Written 2026-12-25 from a design discussion. |
| **Owner decisions pending** | Schema direction (section 7), placement, CI severity (section 11) |
| **Related code** | `cmd/miruken/discover.go` (shared analysis), `bind.go`, `describe.go`, `covar.go`, `contravar.go`, `bivar.go`, `invar.go`, `constraint.go`, `lifestyle.go`, `context/lifestyle.go` |
| **Related commits** | `fcac9b4` structural generator, `6be4775` ignore directives, `c52a9da` regenerated features |

## 1. Purpose

Miruken replaces Java-style annotations with **anonymous struct parameters**:
a handler method takes a `_ *struct{ handles.It; ... }` argument whose
embedded fields are policy markers, filters and constraints, and whose
**struct tags are the annotation arguments**. The argument is never allocated.
Its `reflect.Type` is inspected once at setup and baked into an immutable
`Binding`.

Because the annotation arguments are plain struct tags, **the compiler cannot
check them**. Today every mistake is found (if at all) when `setup.Builder`
builds the runtime, and some mistakes are never found. This document designs a
build-time analyzer that closes that gap, and records why the first simple
design is incomplete and what a complete one needs.

## 2. Problem statement

### 2.1 Mistakes the runtime already rejects (at setup, from `Context()`)

These surface as joined errors from `setup.Builder.Context()`. They are
reported once per process start, with a type name but **no file or line**.

| Mistake | Where checked |
|---|---|
| Method annotation struct has no usable policy / free function's first arg is not a callback spec | `describe.go:228` (`"first argument is not a callback spec"`), `bind.go` `createSpec` |
| Callback field typed as an interface | `bind.go:320` |
| Two fields of the same policy in one annotation struct with the same `key` tag | `bind.go:153` (`addPolicy`, `duplicate key`) |
| `Constructor` and `NoConstructor` on one type | `describe.go:133` |
| Contravariant / invariant / bivariant handler without a callback argument | `contravar.go:17`, `invar.go:17`, `bivar.go:28` |
| Covariant provider without a return value, or more than 2 results | `covar.go:19-20` |
| Bivariant handler without a return value | `bivar.go:29` |
| `error` or `HandleResult` not the last return value; invalid effect return | `covar.go`, `contravar.go`, `invar.go`, `bivar.go` (`validate*Func`) |
| `Named` without a non-empty `name` tag | `constraint.go:236` (`ErrConstraintNameMissing`) |
| `Group` without a non-empty `name` tag | `validates/it.go:80` |
| Filter type with no compatible dynamic methods; bad filter method signatures | `filter.go:622`, `filter.go:659-678` |
| Bad filter spec / provider / constraint / option field in an annotation struct | `bind.go` `parseFilters`, `parseConstraints`, `parseOptions` (the `parseFilters:`, `parseConstraints:`, `parseOptions:` errors) |

### 2.2 Mistakes the runtime **cannot** see (silent)

1. **Unknown tag keys.** In `parseStruct` (`bind.go`), a field that no parser
   claims falls through to `addMetadata`, so it is accepted as opaque
   metadata. `Transactional \`mdoe:"suppress"\`` compiles, starts, and the
   option simply never applies.
2. **Invalid tag values.** Markers read their own tag inline in
   `InitWithTag` and most ignore values they do not recognize:
   - `Single` (`lifestyle.go:102`) sets `covar = (mode == "covariant")`, so
     `mode:"covarient"` is silently `false`.
   - `Scoped` (`context/lifestyle.go:66`) switches over `"covariant"` and
     `"rooted"`; any other option in the comma list is ignored.
3. **Annotation struct with no policy.** A method whose first argument is an
   anonymous struct containing only filters or constraints, with no
   callback in any later argument, is simply not a binding. It is never
   invoked and nothing says so.
4. **Registration drift.** A type that should be registered but is not
   (addressed for the generator by `cmd/miruken`, not by this analyzer).

Category 2.2 is the main value of an analyzer: these bugs have no runtime
signal at all.

### 2.3 Tag consumer inventory (non-`es/`)

All current `InitWithTag` implementers and the keys they read. This is the
corpus a schema must describe.

| Marker | File | Tag key(s) | Value grammar |
|---|---|---|---|
| `Named` | `constraint.go:76` | `name` | non-empty string (required) |
| `Metadata` | `constraint.go:106` | `metadata` | comma list of `key` or `key=value` |
| `Key` | `key.go:15` | `of` | type/key reference |
| `Single` | `lifestyle.go:102` | `mode` | `covariant` |
| `Scoped` | `context/lifestyle.go:66` | `mode` | comma list: `covariant`, `rooted` |
| `Format` | `maps/format.go:73` | `to` / `from` | format string, one of the two |
| `Group` | `validates/it.go:80` | `name` | non-empty string (required) |
| `Required` | `validates/filter.go:25` | `validates` | validation mode string |
| `Load` | `config/factory.go:49` | `path` | comma list, non-empty |
| `Scope` | `security/jwt/login.go:59` | `name` | string |
| `Required` | `security/authorizes/filter.go:32` | `policy` | policy name |
| `Id`, `User`, `Email`, `Role`, `Group`, `Entitlement` | `security/principal/standard.go:40-120` | `name` | claim name |
| `Emit` | `logs/filter.go:29` | `logs` | log level/mode string |
| `Routes` | `api/route.go:57` | `scheme` | comma list of schemes |
| filter fields | `bind.go:410` | `filter` | comma list: `required`, `order=N` |

(`es/` has three more `Metadata` markers; `es/` is excluded from passes unless
asked.) Also: `key` tag handled directly in `bind.go:150`.

## 3. Goals and non-goals

**Goals**
- Report annotation mistakes at build/IDE time with file:line.
- Catch silent mistakes (2.2) that no runtime check can.
- Work for third-party markers, not only the ones in this repository.
- One source of truth per marker's tag schema (no drift), if achievable.
- Zero risk to runtime behavior in the first stage.

**Non-goals**
- Re-implementing dispatch semantics.
- Registration (owned by `cmd/miruken`).
- Whole-program checks such as duplicate providers (owned by the generator's
  warnings; see `cmd/miruken/discover.go` `duplicateProviders`).

## 4. Existing assets to reuse

`cmd/miruken/discover.go` already contains the go/types machinery that the
analyzer needs, and its rules already mirror the runtime's `createSpec`:

- `specOf` / `specFields` / `callbacksIn`: classify the first argument as a
  spec struct, binding group (`DefinesBindingGroup`), or bare callback.
  Handles `types.Unalias` (needed: `handles.It` is an alias).
- `bindSig`: analyzes a method or function signature (callback may follow a
  spec struct; callback source argument vs. dependencies).
- `callbackName`, `isBindingGroupMarker`, `definesBindingGroup`,
  `namedStructs` (unwraps pointer/slice/array/generic args).
- Fixture approach: `cmd/miruken/testdata/fixture` is its own module with a
  `replace` to the repo and is loaded with `GOWORK=off` (see
  `cmd/miruken/discover_test.go`).

Recommendation: extract the shared analysis into an internal package
(for example `internal/annotation`) used by both the generator and the
analyzer, so the two tools cannot disagree about what a handler is.
`golang.org/x/tools` is already in the root `go.mod` (`v0.52.0`), including
`go/analysis`.

## 5. Proposed architecture

- New command `cmd/mirukenvet`, a `go/analysis` analyzer run with
  `go vet -vettool=$(which mirukenvet) ./...` (editor and CI integration come
  from `go vet`). Alternative: a `miruken check` subcommand (see section 11).
- The analyzer exports **Facts** for marker types (their tag schema,
  section 7). `go vet` runs analyzers over dependencies to compute facts, so a
  marker defined in another module reaches the code that uses it.
- Diagnostics carry a stable ID (for suppression and documentation).

### 5.1 Stage 1: structural rules (no schema needed)

Mirrors section 2.1 plus the silent category 3. Proposed IDs:

| ID | Rule | Mirrors |
|---|---|---|
| `MK001` | Annotation struct declares no policy and no later argument is a callback ("method will never be invoked") | new (2.2 item 3) |
| `MK002` | Provider (covariant) has no return value | `covar.go:20` |
| `MK003` | Provider returns more than 2 results | `covar.go:19` |
| `MK004` | `error` / `HandleResult` is not the last return value | `validate*Func` |
| `MK005` | Handler without a callback argument (contravariant, invariant, bivariant) | `ErrConMissingCallback`, `ErrInvMissingCallback`, `ErrBivMissingCallback` |
| `MK006` | Type has both `Constructor` and `NoConstructor` | `describe.go:133` |
| `MK007` | Callback field typed as an interface | `bind.go:320` |
| `MK008` | Two fields of the same policy in one annotation struct with the same `key` tag | `bind.go:153` |
| `MK009` | `Named` / `validates.Group` without a non-empty `name` tag | `ErrConstraintNameMissing`, `validates/it.go:80` |
| `MK010` | Free function (registered by the generator) whose first argument is not a callback spec | `describe.go:228` |

Each rule needs a bad fixture and a good fixture (section 8).

### 5.2 Stage 2: tag validation (needs a schema)

- `MK100` unknown tag key on a marker field (with a "did you mean" hint by
  edit distance).
- `MK101` invalid value for an enumerated key (`mode:"covarient"`).
- `MK102` missing required key (`name` on `Named`).
- `MK103` malformed value grammar (comma lists, `key=value`, `order=N`).

Requires the schema decision in section 7.

## 6. Why the first proposal (doc directive) is incomplete

The first proposal was Option A below (a `//miruken:tag` doc directive on each
marker). It was judged incomplete in review. The reasons, recorded so the next
iteration addresses them:

1. **Two sources of truth.** The schema is a comment; the real behavior is the
   `tag.Lookup` code in `InitWithTag`. They drift silently, which recreates
   the very class of bug the analyzer exists to catch.
2. **Limited expressiveness.** A comment can list keys and enum values, but not
   real grammars: comma lists with per-element options (`Scoped`'s
   `covariant,rooted`), `key=value` pairs (`Metadata`), `order=N`, mutually
   exclusive keys (`Format`'s `to` xor `from`), or required-ness that depends
   on context.
3. **Runtime still silent.** Nothing is enforced when the analyzer is not run
   (tests, other build systems, `go run`).
4. **Group tag merging.** `bind.go:388,434,461` merge a binding group's tag
   into each constituent via `internal.MergeStructTagsWith`. A marker can
   therefore legitimately receive keys intended for a sibling, so neither a
   per-marker comment nor a naive runtime "unknown key" check is correct for
   fields inside a group.

## 7. Schema options

| | Option | Runtime change | Single source of truth | Third-party markers | Verdict |
|---|---|---|---|---|---|
| A | Doc directive `//miruken:tag mode=covariant` on the marker type | none (comments) | no (comment + `Lookup` code) | yes (via Facts) | works, but incomplete (section 6) |
| B | Method on the marker, e.g. `TagSchema()` | additive API | yes | no: the analyzer cannot call code from the program under analysis | rejected |
| C | `Tags()` on `BindingParser` | API change | partial | no | rejected: `BindingParser.parse` is unexported (`bind.go:44`), so third parties cannot implement it, and most tag consumers are `InitWithTag` markers, not parsers |
| D | Make `InitWithTag` strict at setup (error on unknown values) | behavior change | n/a | n/a | complement, not a solution: cannot detect unknown **keys** because of group tag merging |
| **E** | **Declarative schema in code, used by both runtime and analyzer** | additive API + migration of the ~20 `InitWithTag` sites | **yes** | **yes** | **recommended direction; not yet discussed with the owner** |

### 7.1 Option E sketch (proposed, needs review)

Replace ad-hoc `tag.Lookup` code with a small declarative schema that the
marker *both* uses to parse and exposes for analysis:

```go
// in package miruken (additive)
type TagSchema struct {
    Keys []TagKey
}
type TagKey struct {
    Name     string
    Required bool
    Values   []string // enumerated values; nil means free text
    List     bool     // comma separated list of Values
    ExclusiveWith []string
}

// in a marker's package: a package-level composite literal
var singleTags = miruken.TagSchema{Keys: []miruken.TagKey{
    {Name: "mode", Values: []string{"covariant"}},
}}

func (s *Single) InitWithTag(tag reflect.StructTag) error {
    return singleTags.Parse(tag, func(key, value string) { ... })
}
```

- **Runtime:** `Parse` validates keys and values and returns an error at setup
  (this is option D, but driven by the declared schema, so it is exact).
- **Analyzer:** reads `singleTags` **statically** from the AST of its composite
  literal (no code execution), attaches it as a Fact to `Single`, and validates
  every use site. Because the same literal drives both, they cannot drift.
- **Groups:** the analyzer computes the union of the schemas of a binding
  group's member markers; the runtime strictness applies to the field's own
  tag only (the merged tag is not re-validated against each member).
- **Third parties:** any marker that uses the schema is checked, in any module.
- **Cost:** a new public type in the core package, migration of the
  `InitWithTag` sites listed in 2.3, and a decision on whether unknown values
  are errors (breaking for any user relying on silently ignored typos; the
  owner said nobody uses the library yet).

Open question for E: whether `Parse` should be the only supported way to
implement `InitWithTag` (analyzer silently skips markers that do not declare a
schema) or whether undeclared markers are reported (`MK104`).

## 8. Parity and test strategy

The analyzer and the runtime are two implementations of the same rules. To
keep them honest:

- **Conformance corpus.** A fixture module (same pattern as
  `cmd/miruken/testdata/fixture`) with many small `good_*` and `bad_*`
  handler types. For each fixture the test:
  1. runs the real runtime (`setup.New().Specs(...).Context()`) and records
     whether it errors and with which error;
  2. runs the analyzer (`analysistest`) and records the diagnostics;
  3. asserts: **every runtime error has a matching analyzer diagnostic**, and
     every `good_*` fixture has none. (The analyzer may report more, such as
     the silent category in 2.2, but never less.)
- Use `golang.org/x/tools/go/analysis/analysistest` with `// want "..."`
  comments for position-accurate diagnostics.
- **Schema parity (Option E):** a test enumerates every marker that declares a
  schema, feeds every declared key/value combination to its `InitWithTag`, and
  asserts it is accepted; feeds undeclared keys/values and asserts an error.
- **Mutation check:** for each rule, remove it and confirm a fixture fails.
- Run `go vet -vettool` against this repository itself in CI as a smoke test
  (no diagnostics expected after fixing the intentional fixtures with
  suppressions).

## 9. Delivery and integration

- `go vet -vettool=$(which mirukenvet) ./...` is the primary entry point.
  Install with `go install github.com/miruken-go/miruken/cmd/mirukenvet@latest`.
- Editors: gopls does not run arbitrary vettools; integration is via
  `go vet` tasks or golangci-lint's custom analyzer support. Document both.
- **Suppression:** reuse the `//miruken:ignore` convention? That directive
  means "do not register this type" in the generator, so a distinct form is
  safer, for example `//miruken:nolint MK100`. Decide before implementing.
- **Severity:** `go vet` fails the build on any diagnostic. Decide whether
  Stage 2 rules ship as errors or behind a flag until the schemas stabilize.
- `-flags` should allow selecting rule groups (`-structural`, `-tags`).

## 10. Work breakdown

1. **Extract shared analysis** from `cmd/miruken/discover.go` into
   `internal/annotation` (no behavior change; generator tests must still pass).
2. **Analyzer skeleton** (`cmd/mirukenvet`, `analysis.Analyzer`, `analysistest`
   harness, one rule end to end: `MK001`).
3. **Remaining Stage 1 rules** `MK002`-`MK010` with good/bad fixtures.
4. **Conformance corpus** against the real runtime (section 8).
5. **Schema decision** (section 7), then:
   - Option E: add `TagSchema` + `Parse` to the core package; migrate
     `InitWithTag` sites one package at a time, each with schema parity tests;
   - Facts extraction from composite literals; `MK100`-`MK103`.
6. **Docs and CI**: README section, `go vet` smoke test in CI, suppression
   syntax, install instructions.

Relative size: steps 1-4 small to medium and runtime-free; step 5 is the real
work and the only one that touches the runtime (Option E).

## 11. Open decisions (owner)

1. **Schema direction:** A (comments, incomplete), E (declarative schema, more
   complete, touches runtime), or A now and E later.
2. **Placement:** separate `cmd/mirukenvet` vs. `miruken check` subcommand.
   Leaning separate for free `go vet` integration.
3. **CI behavior:** diagnostics fail the build, or warn?
4. **Runtime strictness (D/E):** should unknown tag values/keys become setup
   errors? (Behavior change; acceptable per the owner for an unreleased
   library, but confirm.)
5. **Suppression syntax** (section 9).
6. **Module placement:** root module (as the generator) or a submodule.

## 12. Risks

| Risk | Mitigation |
|---|---|
| Analyzer and runtime drift | conformance corpus (section 8); Option E single source |
| False positives annoy users | ship Stage 1 first (rules mirror existing runtime errors, so near-zero false positives); gate Stage 2 behind a flag |
| Group-tag semantics subtle | analyzer unions member schemas; dedicated fixtures for groups |
| Alias and generic type handling | reuse the already-tested helpers (`types.Unalias`, `namedStructs`) |
| `go vet` facts across modules | verify with a two-module fixture early (step 2) |
| Option E migration touches many packages | migrate incrementally, one marker package per commit, with parity tests |

## 13. How to resume

1. Read `cmd/miruken/discover.go` and `cmd/miruken/discover_test.go`.
2. Run `go test ./cmd/miruken` (loads the fixture module with `GOWORK=off`).
3. Start at step 1 of section 10; steps 1-4 need no owner decision beyond
   placement and suppression syntax.
4. Raise the section 11 decisions with the owner before starting step 5.
