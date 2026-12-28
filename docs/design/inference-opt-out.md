# Opting a provider out of inference

Status: **implemented** (2026-12-28). D1-D4 were taken as recommended.
Date: 2026-12-28. Baseline: `2cbcb73` (branch `feature/es`).
Claims marked **verified** were observed by running code or read in the cited code.
Sections 1 and 4 describe the measurements against the baseline, before the change.

## 1. Problem

A provider that returns `any` can answer a lookup for any type. Inference links it like every other
provider method, so each inferred lookup also tries to resolve the provider's own handler. For two
providers in this repository that attempt always fails in the standard setup:

| Provider | Installed by | How its instance is normally supplied |
|---|---|---|
| `api.Stash.Provide` (`api/stash.go`) | `api.Feature()` | explicit instances only; `NoConstructor` |
| `config.Factory.NewConfiguration` (`config/factory.go`) | `config.Feature()` | explicit instance from the installer; `NoConstructor` |

**Verified:** with both features installed, one `api.Send` to a trivial handler makes four futile
lookups, because the two providers also probe each other:

```
*api.Stash      for  *zzHandler
*config.Factory for  *api.Stash
*config.Factory for  *zzHandler
*api.Stash      for  *config.Factory
```

`config.Factory` is probed although its binding requires the `Load` constraint: the inferred
intercept returns no filters (`methodIntercept.Filters`, `infer.go`), so constraints are not checked
at that stage.

## 2. Proposal

A binding option, `miruken.NoInfer`, declared next to the existing ones (`Strict`, `Optional`,
`SkipFilters`):

```go
func (s *Stash) Provide(
    _ *struct {
        provides.Strict
        miruken.NoInfer
    }, p *provides.It,
) any {
    return s.data[p.Key()]
}
```

**Meaning:** this binding does not, by itself, cause its handler to be inferred.

It does **not** mean "never called through inference". If another binding of the same type creates
the link for that key, inference resolves the handler and every matching binding runs, marked ones
included (**verified**: a marked provider still answered ahead of its unmarked sibling).

It has no effect on direct dispatch: an instance in the chain (`Handlers(...)`, `AddHandlers`, the
per-call `Stash` of `api.Send`) answers exactly as before (**verified** for `Stash`).

The core learns nothing about `api` or `config`. Each provider declares its own intent.

## 3. Implementation

1. `bind.go`: the `NoInfer` type, a `bindingNoInfer` flag, a case in `parseOptions`,
   `BindingBase.NoInfer()` and the rejection used by D3.
2. `describe.go`: reject the marker on constructor and function bindings.
3. `provides/it.go`: a `NoInfer` alias, matching `Strict`.
4. `infer.go`: link the first **inferable** binding for each key.

Step 4 has a trap. `NewInferenceHandler` links **one binding per key**, so skipping inside
`linkBinding` alone would let a marked first binding hide an unmarked sibling.

| Branch | Before | Now |
|---|---|---|
| `bs.index` | the indexed element | the first unmarked binding with the same key, walking forward |
| `bs.invariant` | `bs[0]` | the first unmarked entry |
| `bs.variant` (`any` only) | the last element | **removed** |

The third branch was redundant for linking: `indexedBindingList.insert` always puts the `any` key
in `bs.index`, so it only linked such a binding a second time. Its `addCtor` parameter went with
it.

Removing it changes one behavior (**verified**, found in review). `inferenceGuard` ignores a
duplicate **method** binding, but not a **function** binding, so a function handler keyed on `any`
ran twice through inference and now runs once. This belongs in the release notes.

## 4. Measurements

`api.Send` to a `Single` handler with no dependencies, median of 10 alternating runs:

| Features | Current | With `NoInfer` on both providers | Change |
|---|---|---|---|
| `api` | 4745 ns, 61 allocs, 2376 B | 3141 ns, 44 allocs, 1640 B | -34% time |
| `api` + `config` | 12134 ns, 157 allocs, 6864 B | 3599 ns, 51 allocs, 1840 B | -70% time |

The handler does no work, so these are shares of framework overhead. A handler doing I/O would see
a much smaller percentage; the absolute saving (about 1.6 and 8.5 microseconds per dispatch here)
is the portable figure. The `config` run used a provider whose `Unmarshal` does nothing.

## 5. Behavior change

**Verified:** if another provider *supplies* a `*api.Stash`, inference currently finds it and
consults its `Provide` for any type. With the marker it no longer does.

```go
func (p *stashProvider) Supply(_ *provides.It) *api.Stash { return p.stash }
```

| Scenario (stash holds a value, resolve its type) | Current | Marked |
|---|---|---|
| Stash instance in the chain | found | found |
| `*api.Stash` supplied by a provider method | found | **not found** |
| Resolving `*api.Stash` itself from that provider | found | found |

`*config.Factory` supplied by a provider method would be affected the same way (**not tested**;
same mechanism).

No such provider exists in this repository or in the `demo.microservice` services in the local
workspace (searched for `*api.Stash` and `*config.Factory`). Other consumers are unknown, so this
belongs in the release notes. A consumer who needs the old behavior can put the instance in the
chain with `Handlers(...)`.

## 6. Alternatives considered

- **Check constraints in the inferred intercept.** Would spare `config.Factory` with no marker, but
  not `Stash`, which has no constraint. It is also unsafe as a general rule: only one binding per
  key is linked, so filtering on that binding's constraints could drop a sibling with different
  ones (read in code, not tested).
- **Detect unconstructable types at setup** (`NoConstructor` and no provider of the type).
  Automatic, but it has to reason about every way an instance can reach the chain, including ones
  added after setup.
- **Name the types in `infer.go`.** The core package would depend on knowledge of `api` and
  `config`.
- **Cache inferred lookups.** Cannot remember failures (see `inference-cache.md`, R7), and these
  lookups only fail.

## 7. Decisions for the owner

| # | Question | Recommendation |
|---|---|---|
| D1 | Name | `NoInfer`, following `NoConstructor` |
| D2 | Mark `config.Factory` as well as `Stash`? | Yes. It is the larger saving |
| D3 | The marker on a function or constructor binding | Reject at setup. Skipping a function binding would make it unreachable through inference, and silently ignoring the marker hides a mistake |
| D4 | Accept the change in section 5? | Yes, with a release note |

## 8. Tests

| Behavior | Test |
|---|---|
| A marked provider is not looked up | `test/infer_optout_test.go` |
| An instance in the chain still answers | `test/infer_optout_test.go` |
| A marked binding does not hide a sibling: type key, string key, `any` | `test/infer_optout_test.go` |
| A marked handler method is not inferred | `test/infer_optout_test.go` |
| D3: setup rejects a marked constructor or function | `test/infer_optout_test.go` |
| A supplied `*api.Stash` is no longer consulted | `api/test/stash_infer_test.go` |
| `config.Factory` is not looked up, and `Load` still resolves | `config/test/factory_infer_test.go` |

**Verified:** ignoring the marker, dropping either sibling walk, or dropping the rejection each
fails its tests. All tests pass with `-race` in the root module, `validates/go`, `validates/play`,
`api/http/httpsrv/openapi` and `config/koanf`. `es/goes` and `security/jwt` have no tests.
