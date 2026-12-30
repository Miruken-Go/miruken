# Go `context.Context` support

| | |
|---|---|
| **Status** | Implemented. Written and approved 2026-12-30. |
| **Related code** | `provider.go`, `arg.go`, `api/http/router.go`, `api/schedule.go`, `api/route.go`, `api/http/httpsrv/poly.go` |

## 1. What worked before

A caller supplies a context as a value, and any handler or provider asks for it
as a parameter:

```go
h := miruken.BuildUp(handler, provides.With(ctx))
_, err := api.Post(h, order)

func (o *Orders) Place(_ *handles.It, order PlaceOrder, ctx context.Context) error
```

Checked with a throwaway test:

- It reaches the handler, and handlers reached by a nested `api.Post`.
- A provider can depend on it.
- `PolyHandler` already supplies `r.Context()` to every HTTP message.

## 2. Gaps (now closed)

1. A handler that asks for a context is **unhandled** when the caller supplied
   none. The error names the callback, not the missing context.
2. `api/http/router.go` builds its outbound request with `http.NewRequest`, so a
   cancelled caller does not cancel the call.
3. The router, the batch router and the scheduler create their promises with
   `context.Background()`.
4. `Scheduler.Sequential` starts the next request after the caller has given up.
5. None of this is documented or tested.

A singleton that takes a context in its constructor would keep the first
caller's. This is a usage hazard, to document.

## 3. Decisions

### D1. How a caller passes a context

**Recommended:** keep `provides.With(ctx)`. No signature changes.

The Go convention is `ctx` as the first argument. Following it would change
`Command`, `Execute`, `CommandAll`, `ExecuteAll`, `api.Post`, `api.Send`,
`api.Publish`, `Resolve` and their variants, or double them with `...Context`
forms. The context would still travel on the handler chain, so the new
arguments would add surface without adding ability.

### D2. A handler asks for a context and none was supplied

**Recommended:** give it `context.Background()`.

It is what Go code does when it has nothing better, and it lets one handler
serve both HTTP and in-process callers. A supplied context, including one from a
provider the application registers, still wins. Implement as the last fallback
when `arg.go` resolves a `context.Context` dependency, so dispatch pays nothing
when a context is supplied.

This changes behavior: a call that was unhandled now runs.

### D3. Framework work that blocks

The router sends its request with `http.NewRequestWithContext`, and the
scheduler checks the context between sequential requests.

Both create their promises with the caller's context. This needed a fix in
`promise`, which made a child of the context for every promise and never
released it: about 227 bytes each, held until a cancelable context ended. A
promise now keeps the context itself and creates no child.

### D4. Does dispatch check for cancellation

**Recommended:** no. As with `net/http`, a handler decides what cancellation
means, and dispatch stays free of the cost. The exception is
`Scheduler.Sequential`, which stops before the next request and reports the
context's error.

## 4. Tests

`api/http/httpsrv/test/context_test.go`.

## 5. Not covered

`miruken/context.Context` is a different thing, the scope tree, and shares the
name. Renaming it is a separate, much larger question.
