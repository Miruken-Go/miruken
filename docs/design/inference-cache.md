# Inference cache: analysis and design

Status: **the cache is shelved** (2026-12-28). Do not implement it from this document without
revisiting that. The `Single` shortcut in the filter pipeline shipped separately (`5987ac3`).
The futile lookups in section 13 are addressed in `inference-opt-out.md`; removing them may change
the hit rate reported there, which has not been re-measured.
Date: 2026-12-25. Baseline: `14de802` (branch `feature/es`).

The first attempt at this (2026-12-23) measured a promising number with a cache that ignored
lifestyles and re-entered the resolver while priming, and it broke seven test packages. This document
starts from the other end: what the current behavior is, exactly, what any cache must preserve, and
only then what mechanism can preserve it. Every claim is labelled **verified** (observed by running
code or reading the cited source) or **hypothesis**.

## 1. Summary

- Removing the nested "find the handler instance" lookup entirely would, as an unsound upper bound
  (validity ignored), cut 1350 -> 735 ns (Simple, -46%) and 3000 -> 1800 ns (WithDependency, -40%).
  That is a ceiling for any correct design, not an achievable result.
- A semantically safe trim that needs no cache (skip the filter pipeline when a `Single` instance
  already exists) captures about 7% (17 -> 14 allocs).
- A correct cache is possible only for a narrow, checkable class of resolutions (all participating
  providers are completed `Single` bindings in runtime-backed handlers, in a chain made only of known
  handler kinds). Everything else must take the existing path unchanged. That class is the common
  enterprise case (handlers registered with `Specs`, implicit `Single` constructors), but it is a
  restriction, not a general memo.
- The cache must be verifiable: a shadow-compare mode that is side-effect-free for eligible entries
  lets the entire existing suite act as a differential test.
- Recommended order: pin current behavior with characterization tests (no runtime change), then the
  safe trim, then the cache behind a switch with verify mode. Decisions needed from the owner are in
  section 9.

## 2. How inferred dispatch works today (verified by reading the code)

Setup (`setup/builder.go` `build`): every registered spec goes into one `inferenceHandler`
(`infer.go` `NewInferenceHandler`). Its runtime holds, per policy, bindings that mirror the
registered types:

- a `CtorBinding` is inserted as-is (it provides the handler type);
- every `MethodBinding` (handles, provides, maps, ...) is wrapped as `methodIntercept{binding,
  typ}` where `typ` is the receiver's type;
- `FuncBinding` is inserted as-is.

Dispatch of a callback `C` (for example `Handles`) down the chain:

1. The chain reaches `inferenceHandler.DispatchPolicy` -> `HandlerRuntime.Dispatch` with an
   `inferenceGuard` (allocated per dispatch).
2. A matching binding is a `methodIntercept`. `methodIntercept.Invoke` (`infer.go`) builds a
   `Resolves` callback: key `typ`, constraint `Explicit`, `parent` = `C` if `C` is a `*Provides`,
   `trigger` = `C`, greedy = the callback's greedy flag. It dispatches it with
   `ctx.Handle(resolves, true, nil)`. The lookup is always greedy; the flag only affects what
   `acceptResult` does with each result.
3. The lookup visits every handler in the composer chain, from the context where the call began
   (child first, then `OtherwiseIf(greedy, parent)` in `Context.Handle`) down to the setup chain.
   Providers of `typ` run through their normal binding filter pipelines (this is where lifestyles
   live).
4. For each instance produced, `Resolves.acceptResult` (`resolves.go`) calls
   `DispatchCallback(instance, trigger, greedy, composer)`. This is where the actual handler method
   runs. If not greedy and a prior instance already succeeded, later instances are produced but not
   dispatched.
5. `Invoke` returns `[]any{HandleResult}` so nothing else is appended to the callback's results.

Provider methods of registered types go through the same mechanism one level deeper (the provider's
own type is resolved first, then the original `Provides` callback is dispatched to that instance).

Lifestyles are filters on provider bindings, not properties of the type: `Single`/`single`
(`lifestyle.go`) and `Scoped`/`scoped` (`context/lifestyle.go`). The implicit constructor binding of
every registered type gets `&Single{}` unless a spec says otherwise (`providesPolicy.NewCtorBinding`,
`provides.go`). Implicit constructor bindings carry only `[*Single]` as filter providers (no
`ConstraintProvider`); spec-declared bindings get a `ConstraintProvider` appended.

### What counts as a provider for the lookup (verified by experiment)

Scratch test, since deleted (scenario numbers are used throughout this document):

| # | Scenario | Observed (instance ids that handled the command) |
|---|---|---|
| S1 | Single handler `*X`, three non-greedy calls, then greedy | `[1] [1] [1]`, greedy `[1]` |
| S2 | root `ctx.Store(&X{id:100})` after first call | non-greedy `[1]`, greedy `[1]` (the stored value is **ignored**) |
| S3 | `child.Store(&X{id:200})` | child and parent both `[1]` (ignored) |
| S4 | `Handlers(x)` (explicit instance 300) plus `Specs(&X{})` | non-greedy `[300]`; greedy `[300 1]` |
| S5 | Scoped provider of `*S`; calls from root, child1, child1, child2 | `[1] [2] [2] [3]` (instance per **context where the call began**) |
| S6 | transient provider method + Single constructor for `*X`, non-greedy x3, then greedy x2 | `[1] [3] [4]`; greedy `[5 2] [6 2]` |

Facts derived from these:

- **`Store`/`NewProvider` values never take part.** `provider.Handle` (`provider.go`) only matches
  `*Provides` after `unwrapComposition`; the nested callback is `*Resolves`, a different type. So
  `Context.Store` cannot change what inference resolves.
- **Explicit instance handlers do take part** (S4), via the normal handler-instance path, not the
  nested lookup.
- **Scoped means instance-per-context, so a cache keyed only by type is wrong** (S5).
- **Transient providers run on every call even when their result is not used** (S6: each non-greedy
  call still constructs a new transient instance, 3, 4, ... while the dispatched instance is the
  first success). Skipping the lookup would change observable side effects, so transient
  participants make a resolution ineligible.
- Several providers can contribute to one lookup; order follows chain order.

### Where the time goes (allocation profile, 17 allocs/op for inferred Simple)

The profile is by allocating function, not by source line, so the attribution below is approximate:
the totals per function are verified, the mapping of individual allocations to purposes is my
inference.

Attribution by allocating function: `CompositionScope` for the call and `Composition` wrappers for
nested lookups (3), `inferenceGuard` (2: once for the original callback, once for the nested
`Resolves`), `Handles` callback (1), `Resolves` (1-2), the `Single` constructor binding's filter
pipeline (3), `CallbackBase.AddResult` (1), `CurrentHandlerRuntimeFactory`/filter options per scope
(2), and the reflective handler call (3: `resolveArgs`, `callFuncWithArgs`, `MethodBinding.Invoke`).
Inference specifically accounts for roughly 9-10 of the 17 (approximate, see above).

## 3. Measured bounds

Verified. Same-process A/B, minimum of 3-6 runs. The machine was loaded, so absolute ns are noisy;
allocation counts are exact.

| Variant | Simple ns / allocs | WithDependency ns / allocs |
|---|---|---|
| Today (`14de802`) | 1350 / 17 | 3000 / 37 |
| `Single` peek: skip the filter pipeline when a `Single` instance exists (semantically safe) | 1257 / 14 (-7%) | 2830 / 31 (-6%) |
| Memo of the resolved instance, **validity ignored** (upper bound, not correct) | 735 / 11 (-46%) | 1800 / 25 (-40%) |
| Direct instance dispatch, no inference at all (floor for this architecture) | 547 / 8 | - |

The upper bound tells us the ceiling, not what is achievable safely. A correct implementation adds
validation work on every hit.

## 4. Requirements: behaviors a cache must preserve

Each is a testable obligation (section 8).

- **R1 Lifestyles.** Single once; Scoped once per context; Transient every call, including its
  side effects when the result is not dispatched (S6).
- **R2 Order and greediness.** Same instance order; non-greedy dispatches only through the first
  success; greedy dispatches to all.
- **R3 Provider filters.** Any filter on a provider binding (authorization, validation, user
  filters, constraints) still runs on every resolution unless it is provably a pass-through.
- **R4 Failure behavior.** Errors, panics and asynchronous construction are never cached; a failed
  `Single` retries on the next resolution (`singleEntry.get`).
- **R5 Dynamic chains.** `AppendHandlers`, `InsertHandlers`, `RemoveHandlers`, `ResetHandlers`,
  per-request child contexts, `BuildUp` decorators all change what a lookup can see. A hit must be
  impossible whenever the set of possible providers differs from the one observed at fill time.
- **R6 Context lifetime.** Scoped instances are disposed when their context ends
  (`scopedEntry.get` observers); a cache must not hold or serve them past that.
- **R7 Negative results are state.** A provider that was attempted but produced nothing (for
  example a constructor whose dependency is unsatisfied, as in `SpecificationProvider` in
  `test/provides_test.go`) may succeed later when the chain changes; a cache must not freeze the
  absence.
- **R8 Cycle protection.** `Provides.inProgress`/`CanDispatch` and `inferenceGuard` behavior for
  first-time resolution must be unchanged.
- **R9 Concurrency.** Reads lock-free or cheaper than today; no data races (`-race` clean);
  publication of entries safe.
- **R10 Observers and extensibility.** Handler runtime observers and user-supplied `Handler`
  implementations in the chain keep working. A chain containing a handler we cannot reason about
  must take the existing path.

## 5. Why a naive memo is wrong (verified or derived)

| Naive design | Breaks | Evidence |
|---|---|---|
| Cache the instance per type | Scoped (R1), Transient (R1), per-request contexts | S5, S6 |
| Re-resolve once to prime the cache | Re-enters inference; stack overflow when the type is a provider (first attempt) | observed again in a spike on 2026-12-25 |
| Cache after first success | Later-added providers (R5), negative results (R7) | `Specs`+`Handlers` combinations (S4), `SpecificationProvider` test |
| Key by chain object identity | Never hits: each request creates a new child context | `Context.NewChild` in the HTTP server path |
| Treat all filters as pass-through | Skips authorization/validation/user filters (R3) | filter pipeline on provider bindings |

## 6. Design options

### A. Status quo plus allocation trims (no cache)

Trim work in the nested path without changing what it does: the `Single` peek (-3 allocs, measured
-7%); fold the second `inferenceGuard`; avoid one of the two `Composition` wrappers. Risk: low.
Gain: roughly 7%, perhaps 10-15% with the unmeasured trims (**hypothesis** for the latter).

### B. Eligibility-checked memo of resolved instances (the cache)

Idea: memoize, per `methodIntercept`, the ordered list of instances that the lookup produced, but
only when the resolution was provably pure, and serve it only when the chain still has the same
possible providers.

Fill: while the real resolution runs, record a trace (which bindings produced results, which were
attempted without a result, whether any error or promise occurred). The memo is populated from
the real results as they are accepted, never by issuing a second lookup (section 5).

Eligible only if, at fill time:

- E1 every binding that took part is a framework constructor/provider binding whose complete filter
  list is `{Single whose entry is done}` plus an empty `ConstraintProvider`;
- E2 no binding was attempted without producing a result (R7);
- E3 no error, panic or promise (R4);
- E4 every handler node in the composer chain is a kind we know to be transparent for `Resolves`
  (section 7), otherwise the chain is opaque and ineligible (R10).

Hit: the entry applies when the current chain's provider-relevant sources (the ordered list of
runtime-backed handlers that have `Provides` bindings, by identity) are identical to the entry's.
Hits then run the same `acceptResult` loop over the cached instances. Entries are published
copy-on-write; no locks on the read path.

Why this key works: Context nodes whose handler list contains only `NewProvider` values are
irrelevant to `Resolves` (verified, S2/S3), so a per-request child context with no additions has the
same relevant sources as its parent. `child.AppendHandlers(handlerWithProvides)` changes the
relevant sources, which makes the entry not apply (R5) and the full path run.

Cost of validation: measured in the prototype (section 12): 27-41 ns and zero allocations for chains
of up to three nested contexts with two relevant sources, using an allocation-free matcher and an
optional walk method on the known handler kinds. No per-node memoization was needed.

Not covered in v1: Scoped providers (needs per-context keying and disposal coupling, R6), anything
with a transient or filtered provider.

### C. Setup-time plans

Precompute, per inferred type, the list of provider bindings in the inference runtime so lookup
skips index matching. The filter pipelines and chain walk still happen. Estimated gain is small
(**hypothesis**); not recommended on its own.

### D. Explicit closed-world mode

An opt-in builder option (for example `Sealed()`) declaring that no runtime-backed provider will be
added to any context after setup. That makes the chain relevance check unnecessary: the sealed
inference runtime is the only possible source (plus explicit handlers fixed at setup). Simpler and
faster than B, but moves correctness to a contract the application must honor, and silently
misbehaves if violated unless a context mutation under a sealed setup panics or logs. This is a
product decision for the owner (section 9, D1).

## 7. Chain taxonomy: who can affect a `Resolves` lookup

The list of `Handle` implementations is verified by grep; the transparency of each kind is a
**hypothesis** until audited and tested.

| Handler kind (source) | Role for `Resolves` | Treatment in B |
|---|---|---|
| `Context` / `MutableHandlers` (`context/context.go`, `build.go`) | container; contributes via its items | walk items; mutation changes the relevant set |
| `withHandler` / `withHandlers` (`build.go`) | container | walk |
| `inferenceHandler` (`infer.go`) | source (runtime-backed) | relevant source |
| `handlerAdapter` of an instance (`handler.go`) | source via its runtime | relevant source |
| `CurrentHandlerRuntimeFactoryProvider` (`describe.go`) | answers a different callback | irrelevant |
| `provider` (`NewProvider`, `provider.go`) | ignores `*Resolves` (verified) | irrelevant |
| `CompositionScope`, `axisScope`, `optionsHandler`, `batchHandler`, `noBatchHandler`, `callSemantics` | decorators/wrappers | need an audit; assume opaque until each is proven transparent |
| `filterHandler` from `FilterFunc.BuildUp` (`build.go`) | user code can intercept any callback | opaque |
| user `Handler` implementations (for example `security/login/callback`) | arbitrary | opaque |

The default is conservative: anything not on the allow-list makes the chain opaque and the existing
path runs. The audit of the decorators is part of the work, because the HTTP server builds chains
with several of them.

## 8. Verification plan

This is what would make the change trustworthy; it is also the part that was missing last time.

1. **Characterization tests first (no runtime change).** Land S1-S6 and the invalidation triggers
   below as tests against current behavior, so any later change that alters semantics fails
   immediately.
2. **Shadow-compare ("verify") mode.** With verify on, every cache hit also performs a fresh
   *lookup-only* resolution (a `Resolves` whose acceptor collects instances and dispatches
   nothing) and requires the same ordered instance list. For eligible entries this is
   side-effect-free (E1: only completed `Single` bindings). The entire existing suite then runs as a
   differential test via a build tag or environment variable in CI.
3. **Invalidation tests.** One per trigger: `AppendHandlers`/`InsertHandlers`/`RemoveHandlers`/
   `ResetHandlers` of a provider-capable handler; child context additions; adding a transient or
   scoped provider of the same type; a provider that fails then succeeds; an asynchronous provider;
   a `FilterFunc` in the chain; a user `Handler` in the chain; context end.
4. **Randomized model test.** Generate random sequences of mutations and calls over a small handler
   set, run each sequence with the cache on and off, and require identical observable results
   (instance ids in order, `HandleResult`).
5. **Race tests.** Concurrent calls plus concurrent mutations under `-race`.
6. **Allocation assertions.** `testing.AllocsPerRun` on hits so regressions in the fast path are
   caught.
7. **Rollout switch.** `setup.Builder` option to disable the cache (and a decision on the default).

## 9. Decisions needed from the owner

- **D1 Closed-world contract versus automatic detection.** B detects safety automatically and
  falls back conservatively; D asks the application to promise a sealed handler graph. B is more
  work and more machinery but cannot silently change behavior; D is simple and fast but trusts the
  application. Could also ship B and add D later as an optimization. Recommendation: B first.
- **D2 Scope of v1.** Single only (recommended), or include Scoped per context?
- **D3 Default.** Cache on by default with a disable switch, or opt-in until it has soaked?
- **D4 Order of work.** Characterization tests first (recommended; cheap and valuable on their own),
  then the safe `Single` peek, then B with verify mode.
- **D5 Opaque chains.** Is it acceptable that an application using a custom `FilterFunc` or a custom
  `Handler` in its chain gets no caching, or should those be able to declare themselves transparent
  (for example by implementing a small marker interface)?

### Decisions taken (2026-12-25, owner delegated; revisit any of them)

- D1: automatic detection with conservative fallback; a `Sealed()` contract can be added later as an
  optimization.
- D2: `Single` only in v1.
- D3: opt-in until it has soaked (verify mode green across the whole suite and real usage), then
  flip the default; the disable switch stays.
- D4: characterization tests first, then the `Single` peek, then the cache behind verify mode.
- D5: opaque chains get no caching in v1; a transparency marker is a v2 option once the allow-list
  audit exists.

## 10. Risks that remain even with this design

- The allow-list audit (section 7) could be incomplete; mitigated by a conservative default, verify
  mode and the randomized model test, not eliminated.
- Validation cost may eat much of the gain. Measured (section 12): it did not; the prototype hit path
  is within about 50 ns of the section 3 upper bound. This holds for the shallow chains measured; cost
  grows linearly with the number of relevant sources and should be re-measured for large applications.
- Two mechanisms (the nested lookup and the memo) that must agree forever; verify mode and the
  characterization tests are the guard.
- **Composer identity on a hit.** Resolved (section 12): the two composers are identical exactly when
  `ctx.Composer` is a `*CompositionScope`, and differ otherwise. A hit must therefore be taken only
  when `ctx.Composer` is a `*CompositionScope`; this is a hard guard, not an optimization.
- **What stays outside the memo.** The outer `inferenceGuard` (once-per-handler-type per dispatch)
  and the matching of the `methodIntercept` binding happen before `methodIntercept.Invoke`; the memo
  replaces only the nested lookup, so those guarantees are untouched. This should be asserted by the
  existing `test/infer_guard_test.go` cases running with the cache on.
- **Concurrent first fill.** Several goroutines can miss at once. The policy must be defined
  (recommended: each runs the normal path and the first to finish publishes; no waiting, no
  duplicated side effects because eligible resolutions are pure `Single` lookups) and covered by a
  race test.
- The interaction with typed invokers (`docs/design/typed-invokers.md`): independent, and together
  they target the 350-450 ns range.

## 11. What I would do next, if approved

1. Land the characterization tests (S1-S6 and the invalidation triggers) against current behavior.
2. Implement the `Single` peek (option A) with tests; measure.
3. Prototype B in a worktree with verify mode and the audit of the decorators; measure real hit
   cost; report before merging anything.

## 12. Prototype results (2026-12-25)

Throwaway worktree at `5987ac3`; the patch is kept outside the repo and nothing was merged. The
prototype fills the memo from the instances `Resolves.acceptResult` actually accepts (never from a
second lookup), serves hits through a composer guard and an allocation-free source walk, and counts
bindings attempted versus bindings that took the completed-`Single` peek.

### Q1: composer identity (verified)

- Probe in both `methodIntercept.Invoke` and `Resolves.acceptResult`, matched per trigger callback,
  over the whole repository suite: 806 pairs, all identical `*CompositionScope`; no differences, no
  orphans.
- Derivation, confirmed with a direct test: `CompositionScope.Handle` sets `composer = c` when the
  incoming composer is nil, so a lookup started from a scope keeps that scope. If `ctx.Composer` is
  not a scope (for example `ctx.Handle(cmd, false, BuildUp(ctx, With(x)))`), the nested lookup
  wraps it in a new scope: `invoke` sees a `*withHandler`, `accept` sees a fresh
  `*CompositionScope`.
- Consequence: guard hits with `ctx.Composer.(*CompositionScope)`; anything else takes the existing
  path. The cached path then dispatches with exactly the composer the original would have used.

### Q2: validation cost (measured)

Allocation-free walk (`SourceMatcher`, optional `WalkSources` on `Context`, type switch over the
known kinds in the root package), compared against a stored source list:

| Chain | Sources | ns/op | allocs |
|---|---|---|---|
| root context | 2 | 27 | 0 |
| child | 2 | 33 | 0 |
| 3 nested children | 2 | 41 | 0 |

Change detection verified: appending a runtime-backed handler to a child changes the walk result; a
chain containing a `FilterFunc` decorator is reported opaque.

### End to end (measured)

Inferred Simple dispatch, same process: 1358 ns / 15 allocs with the memo off, **784 ns / 12 allocs**
with it on (-42%).

### The characterization tests as an oracle (verified)

With the memo enabled and **no** eligibility check, the entire repository suite passes except exactly
three of the characterization tests: `TestInferScopedIsPerContext`,
`TestInferTransientProviderRunsEveryCall` and `TestInferSingleWithFilterStillFilters`. That is
Scoped (R1), transient providers (R1) and a provider carrying an extra filter (R3). With the
eligibility rule below, the whole suite passes with the memo on, and `-race` passes on the core,
context, api, security and setup packages.

### Eligibility rule that held up

Fill the memo only when every binding attempted by the lookup took the completed-`Single` peek and
produced exactly one accepted instance: `attempts == peeks == len(accepted)`. This unifies E1 (all
participants are completed `Single` with no outer filter) and E2 (no attempt without a result) in
one check that reuses the peek from `5987ac3`, so the memo's eligibility and the shortcut can never
disagree.

### Gaps the prototype did not close (must be addressed before any merge)

1. **Fill race.** The prototype walks the chain after the lookup. If the chain mutates in between,
   the stored sources and the stored instances could belong to different chains. Required: walk
   before and after the lookup and store only if the two walks are identical.
2. **Hit semantics.** The prototype's hit loop dispatches to each cached instance and returns the
   combined `HandleResult` as the effective result. The original returns the error when the combined
   result is an error and respects `stop`. The hit loop must reproduce `acceptResult`/`Invoke`
   exactly, including errors; verify mode should compare the combined `HandleResult` too.
3. **Verify mode** (shadow lookup compare) is specified but not implemented.
4. **Not covered:** `singleCovar` (covariant `Single`, no peek), Scoped, provider-method inference
   with a `*Provides` parent, asynchronous results; all are ineligible and take the existing path.
5. **Opt-in switch** (D3) and the production shape of the walker (an unexported interface versus
   the exported spike hook) are unimplemented.
6. Only shallow chains were benchmarked.

## 13. Walkability of real request chains (2026-12-26)

Measured with the prototype from section 12, instrumented at every inference lookup, run over each
package's own tests (so this is the shape of the chains our tests build, including the `api` and
`httpsrv` server paths; it is not production traffic).

### Decorator audit (transparency for a `Resolves` lookup)

A `Resolves` reaches decorators wrapped in a `*Composition` and has type `*Resolves`, not `*Provides`.

| Handler | Verdict | Reason (from the source) |
|---|---|---|
| `optionsHandler` | transparent | reacts only to option callbacks, otherwise delegates |
| `callSemantics` | transparent | passes composed callbacks through; semantics apply to the outer callback only |
| `HandleContext` as a handler | transparent | forwards to `ctx.Composer` |
| `axisScope` | transparent | composed callbacks go straight to the wrapped handler |
| `filterHandler` (non-reentrant) | transparent | bypassed for composed callbacks |
| `filterHandler` (`Reentrant`) | opaque | applies to composed callbacks too |
| `batchHandler` | opaque (v1) | with an active batch the lookup is offered to the batch's handlers first |
| `noBatchHandler` | opaque | re-wraps the callback in a different type |
| user `Handler` implementations | opaque | arbitrary |

### Walkable chains

| Before the audit | After |
|---|---|
| `httpsrv`: 0 of 591 walkable (559 blocked by `optionsHandler`) | 529 of 591 (90%); rest `batchHandler` |
| `api`: 0 walkable (opaque decorators) | 149 of 169 (88%); rest `batchHandler` |
| `stdjson`, `maps`, `security`, `setup`, `validates`, `context` | all walkable |

With the audited allow-list the full repository suite passes with the memo enabled, and `-race`
passes on the request-path packages. The only failure was a stale spike assertion that a
non-reentrant `FilterFunc` is opaque.

### Walkable is not the same as a hit

In the `httpsrv`, `api` and `stdjson` tests the prototype produced **0 hits**, while the core
package produced 99. Every request-path lookup also attempts `*api.Stash.Provide`:

- `api.Stash` (`api/stash.go`) is transient storage of data (`map[any]any`). The api feature
  registers the type with `Specs(&Stash{})` and installs a root instance with `Handlers(NewStash(true))`;
  `newStash` (`api/message.go`) adds a new instance to the handler for every Post, Send and Publish. It has
  `NoConstructor` and a `Strict` provider method `Provide` that returns `s.data[key]`, so its binding
  key is `any`. It is attempted on every lookup, twice: once as the explicit instance and once
  as an inferred binding.
- It is stateful, so the "an attempt that produced nothing disqualifies the lookup" rule (E2) is
  correct to refuse it, and a fresh instance per call defeats identity-based source matching.

If `Stash` were handled, the successful lookups would be eligible: in the `httpsrv` tests 170 of the
non-failing lookups are eligible if the Stash attempts are ignored (`api`: 17, `stdjson`: 68).

### A separate and larger finding: futile nested lookups

In the `httpsrv` tests **311 inference lookups are for `*api.Stash` and all fail** (`NOTHANDLED`),
against 170 productive ones. They come from the inferred `Stash.Provide` binding: every dispatch
makes inference try to resolve a `*api.Stash` instance through the chain, which nothing in the
registry can supply (only explicit per-call instances exist). Each is a full nested lookup that
cannot succeed. This is wasted work independent of the cache and is not addressed by it:
negative results must not be cached (R7).

### Consequences for the plan

1. The cache as designed would give **no benefit on the `api`/`httpsrv` request path** until
   `Stash` participates in validation (state key instead of identity) or is excluded from inference.
2. Eliminating futile inferred lookups for types that no registered binding can construct looks
   like a high-value, separate optimization. Not yet designed or measured; it needs the same
   correctness analysis (an explicit instance of the type in the chain, `Explicit` semantics, opaque
   handlers).
3. Measurements so far support the cache for the core (`test` package) shapes and for chains
   containing only audited decorators, not yet for the server request path.

