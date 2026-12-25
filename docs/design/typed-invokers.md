# Typed invokers: spike results and design

Status: spike complete, no runtime code changed. Draft for decision.
Date: 2026-12-25. Baseline commit: `3a6fc0c` (branch `feature/es`).

## Verdict

Typed invokers work and are feasible for every handler shape in this repository, but on their own
they are a smaller win than previously estimated.

| Scenario (min of 4 runs, ns/op, allocs/op) | Reflective | Typed | Change |
|---|---|---|---|
| Direct instance (`WithoutInference`), no deps | 559 / 8 | 357 / 5 | **-36%** |
| Inferred (default `setup.New().Specs`), no deps | 1383 / 17 | 1154 / 14 | -17% |
| Inferred, one dependency | 3053 / 37 | 2804 / 34 | -9% |
| Inferred, returns a value | 1888 / 33 | 1641 / 29 | -13% |
| Greedy dispatch (2 handlers) | 2596 / 34 | 2366 / 31 | -9% |

The cost of a typical dispatch is dominated by inference (finding the handler instance by
re-dispatching a `Provides` callback), not by `reflect.Call`. Typed invokers remove the reflection
cost (-36% when the instance is known), but inference costs about 800 ns and stays.

Earlier I called typed invokers "the only route to a few-x speedup". That is only true in
combination with an inference cache: alone they give 9-17% on the default path.

**Recommendation:** do not build the generator support first. Revisit the (tabled) inference cache
design, because it is the larger lever (a crude version measured -42%). Typed invokers become worth
building after that, because together they reach about 350-450 ns, roughly 3-4x better than today.

## Method

- Throwaway git worktree at `3a6fc0c`; patch kept outside the repo (not committed).
- `TypedInvoker func(HandleContext) ([]any, *promise.Promise[[]any], error)` stored on
  `MethodBinding`; `MethodBinding.Invoke` calls it when present and `initArgs == nil`, else the
  reflective `funcCall.Invoke`.
- Registry keyed by (receiver `reflect.Type`, method name), consulted where the policies create a
  `MethodBinding` (`contravar.go`, `covar.go`, `bivar.go`, `invar.go`).
- Three hand-written invokers standing in for generated code (`BenchHandler`,
  `BenchMultiReturnHandler`, `BenchDepHandler`), using two small helpers:
  - `SourceArg[T](ctx)`: the typed form of `sourceArg.resolve` (assert `T`, else deref `*T`).
  - `DepArg[T](ctx, i)`: calls the binding's existing `DependencyArg.resolve`, then
    `v.Interface().(T)`. Synchronous only in the spike.
- A/B inside one process with a toggle, so machine load affects both sides equally. The machine was
  heavily loaded, so absolute ns are noisy; allocation counts are exact and the ratios were stable
  across repeated runs.
- Equivalence test: the typed dependency handler produced the same result as the reflective one.
- Shape inventory with `go/types` over the repo (reusing the structural generator's `bindSig`).

## Where the time goes after typed invocation

Profile of the typed, inferred Simple case (non-idle samples):

- `methodIntercept.Invoke` (the inference re-dispatch through `Provides`): about 70% of the call.
- `CallbackBase.ReceiveResult` / `AddResult` / `Resolves.acceptResult`: about 5%.
- `CompositionScope.Handle` and `Composition.Dispatch`: 10-12%.
- The handler method itself: negligible.

Direct typed dispatch (357 ns, 5 allocs) is therefore the floor of the current architecture.
Its remaining allocations are the `Handles` callback (176 B), the `CompositionScope`, the
per-binding `[]any` results slice and the `HandleContext`/closure state. Removing those needs
callback pooling or a different callback representation, which is a separate and larger design.

## Shape inventory (non-`es`, including tests)

225 bindings: 218 methods and 7 free functions (7 on unexported types, 0 generic).

| Policy | Count | | Dependency/extra parameter kinds | Occurrences |
|---|---|---|---|---|
| Handles | 104 | | pointer | 95 |
| Provides | 56 | | struct value | 42 |
| maps.It | 28 | | interface | 26 |
| Creates | 12 | | `HandleContext` | 20 |
| validates.It | 7 | | dependency spec (anonymous struct) | 18 |
| authorizes.It | 2 | | `Handler` | 13 |
| other (callback-typed) | 16 | | callback / callback source | 24 |
| | | | slice, map, basic | 7 / 6 / 10 |
| | | | promise-typed | 2 |

Results: value 49, pointer 38, interface 35, `error` 32, promise 29, `HandleResult` 20, slice 12.

There are about 125 distinct full shapes, with a long tail (the top shape covers 11 bindings). A
generator therefore has to emit code per parameter and per result, composed, not from per-shape
templates.

## Feasibility by construct

| Construct | Frequency | Typed emission | Notes |
|---|---|---|---|
| Spec/marker first argument | all | trivial | zero value, not passed through |
| Callback source (`sourceArg`) | most Handles/Creates/Maps | easy | `SourceArg[T]`; keeps the assert-or-deref semantics, including value-typed sources |
| Callback argument (`CallbackArg`) | 24 | easy | assert against the parameter type, else zero value as today |
| `Handler`, `HandleContext` | 33 | easy | `ctx.Composer`, `ctx` |
| Plain dependency (pointer/struct/interface parameters, 163 total including callback sources) | most | medium | keep resolution in the runtime (`DepArg`), only the conversion is typed; resolution is a nested dispatch and is not removed |
| Dependency with resolver/spec (`Optional`, `Strict`, custom `DependencyResolver`) | 18 | medium | the runtime `DependencyArg` already carries the flags; emit `DepArg` calls unchanged |
| Slice dependency (`[]T`) | 7 | medium | needs the `CopySliceIndirect` conversion; wrap in a helper |
| Promise-typed / async dependency | 2 | hard | the async coerce/lift logic in `resolveArgs` must be preserved; keep these bindings on the reflective path at first |
| Results: none, `error`, `HandleResult`, value, `(T, error)`, `(T, HandleResult)` | most | easy | build `[]any` exactly as `callFuncWithArgs` does so `acceptResults`/`mergeOutput` are unchanged |
| Results: promise, effects | 29 + few | medium | the `[]any` still carries the promise; `mergeOutput` stays outside the invoker |
| Free functions | 7 | easy | no receiver; same helpers |
| Unexported types/params | 7 | easy | generated file lives in the same package as `feature.go` |
| Handler methods defined on embedded/promoted types | not measured | unknown | needs a check; fall back to reflection when the method is promoted |

Nothing found that cannot be expressed, but async dependencies and promoted methods should start on
the reflective fallback.

## Design (if built)

1. **Fallback-first.** A binding without a registered invoker uses the existing reflective path, so
   the generator can be introduced incrementally and nothing breaks when a feature file is stale.
2. **Registry key and signature guard.** Key by (receiver type, method name) and store the method's
   `reflect.Type` (or a signature string). At binding creation, use the invoker only if the stored
   signature equals the current method type; otherwise fall back. This prevents a stale generated
   file from calling a changed method. Free functions key by `reflect.Value.Pointer()` plus the
   same guard.
3. **Where it plugs in.** `funcCall`, not only `MethodBinding`, so `FuncBinding` and the `Provides`
   covariant paths (`covar.go`, 56 bindings) benefit. The spike only wired `MethodBinding` and the
   contravariant policy.
4. **Generation.** Extend `cmd/miruken` to emit an `init`-time registration per binding next to the
   existing feature registration, using its existing `bindSig`-style analysis of signatures. It
   already knows the spec struct, callback source and dependency parameters.
5. **Semantics to preserve exactly** (taken from `funcbind.go` and `arg.go`): argument order and
   the receiver offset in `argTypes`; `bindingAsync` lift/coerce; `Optional`/`Strict`; the
   callback-source deref rule; result slice shape; `UnresolvedArgError` wrapping; behavior when a
   dependency resolves to a promise.
6. **Equivalence testing.** For every binding in the repo, run the existing suite with invokers on
   and off (the spike used a global toggle for this) and require identical results. The conformance
   corpus idea from the analyzer design applies here too.
7. **Panics and errors:** the typed path must produce the same errors as the reflective one for
   unresolved arguments.

## Cost and risk

- Generator work: argument and result emitters for the constructs above (moderate), signature guard
  and fallback (small), equivalence harness (moderate), docs and `go generate` integration (small).
  I would estimate this as a multi-day piece of work, with the async and slice dependencies the
  riskiest parts. This is an estimate from the shape inventory, not a measurement.
- Risk: duplicated argument semantics in two places (runtime and generator) can drift. The
  equivalence harness is the mitigation; the analyzer design's shared-schema direction would also
  reduce this.
- Gain on the default path is modest (9-17%) until inference is also addressed.

## Projection

| Combination | Estimated inferred Simple dispatch |
|---|---|
| Today | 1383 ns, 17 allocs |
| Typed invokers only | about 1150 ns, 14 allocs (measured) |
| Inference cache only | about 870 ns (crude prototype; not a correct implementation) |
| Both | about 350-450 ns (direct typed measured at 357 ns / 5 allocs) |

So roughly 3-4x better than today at best. Rust-class dispatch (tens of nanoseconds) is not
reachable with this architecture: it would also require removing the callback allocation, the
composition scope and interface boxing, which is a redesign of the dispatch model, not an
optimization of the current one.

## Open decisions

1. Order of work: inference cache redesign first (recommended), or typed invokers first.
2. Whether `funcCall` (all policies) or only `MethodBinding` should carry the invoker. Recommended:
   `funcCall`.
3. Whether to keep async and slice dependencies on the reflective path in v1. Recommended: yes.
4. Whether the generator emits registrations in `feature.go` or in a separate generated file.
5. Whether to invest in removing the remaining direct-dispatch allocations (callback, scope,
   results slice), which is the only way to go below roughly 300 ns.

## Reproducing the spike

The patch is not in the repo. To redo it: add an optional `TypedInvoker` to `MethodBinding`
(called from `Invoke` when `initArgs == nil`), a registry consulted in the four policies'
`NewMethodBinding`, `SourceArg`/`DepArg` helpers, and register hand-written closures for
`BenchHandler`, `BenchMultiReturnHandler` and `BenchDepHandler` from a test `init`. Benchmark with a
toggle that routes the closure to `funcCall.Invoke`, once with default inference and once with
`WithoutInference().Specs(h).Handlers(h)`.
