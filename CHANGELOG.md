# Changelog

Notable changes to the Miruken modules, which share one version.  Add each
change under an "Unreleased" heading, creating it above the last release if
needed, in the commit that makes it.  Releasing puts the version on that
heading and publishes the section as the release notes.  Releases before 2.2.0
are described on the
[releases page](https://github.com/Miruken-Go/miruken/releases).

## Unreleased

### Added

- `miruken -check` writes nothing and fails when a generated file is missing or
  out of date, for use in CI.
- `miruken -tags` finds types in files which need build tags.

### Changed

- `security.Subject` is read only. Login modules are given a
  `security.MutableSubject`, and only they change a subject. `NewSubject`
  returns a `MutableSubject`, and `security.Snapshot` makes a read only copy.
  A login module of your own must change its signature. One which does not
  still compiles, and fails when someone logs in.
- `security.SystemSubject` no longer has methods which panic on change.

### Removed

- The deprecated `miruken -suffix` flag.

### Fixed

- The `miruken` generator fails on syntax errors and a missing directory, and
  warns on type errors which may hide types. It empties a feature file whose
  types were all removed, and writes `feature_ext_test.go` for an external test
  package instead of overwriting the internal one's `feature_test.go`.
- Generated files now name the right path to the generator in their header.
  Existing files are left as they are until their types change.
- Ending a context while another goroutine resolved from it could leave a
  `Scoped` instance which was never disposed, notify observers twice, or leave a
  child created at the same moment never ended. `Context.State` is now safe to
  read concurrently.
- HTTP authentication emptied the subject of a request while work could still
  hold it, and did not wait for logout.
- `login.Context.Login` after `Logout` returned the logged out subject without
  authenticating again.
- Using one `login.Context` from several goroutines was a data race.

## 2.2.3

### Fixed

- Batching from concurrent async handlers could crash on a shared map or
  create two batchers of one type.
- Using a stash from several goroutines could crash on its map.
- Async validators adding errors to one `Outcome` could crash the process.
- Callers of `StashGetOrPut` and its variants who missed at the same time
  could each receive a different value.
- A message routed while its batch was completing could wait forever, and
  completing a batch raced with work still running in it.
- `play` validation with a translator reported other field paths than without
  one, when tag names were registered.
- OpenAPI: a type both accepted and returned could lose its endpoint or leave a
  dangling reference, and documents shared the components and paths of the base.
- The OpenAPI handler kept a copy of the document for every `Host` header sent.

## 2.2.2

### Added

- `promise.Recover` handles the failure of a promise, giving a value in its
  place or another error.
- `httpsrv.Options.MaxBodyBytes` limits the body of an API request.  It is
  10 MB unless set, and a larger body is answered with 413.  It was unlimited,
  which a negative value restores.

### Removed

- `either.Monad` accepted values of any type, so a mismatched `Map` did nothing.
  It is now a struct checked by the compiler. `Left` and `Right` take the other
  type first, as in `either.Left[time.Time](candidate)`, and `api.Failure`
  takes the success type the same way. The JSON format is unchanged.
- `authorizes.Builder.WithSubject`, which had no effect.  Policies receive the
  subject as a dependency.

### Changed

- JWT login rejects a token without an expiry. The module option
  `expiry: optional` accepts one.
- The JWT module now fails to start without `issuer` and `audience`. Any
  issuer was accepted before when none was configured.

### Fixed

- `koanf.ConvertSlices` could drop the named keys of a map that also had
  numbered ones, and panicked on a negative number.
- A handler taking options by pointer with `FromOptions` panicked.
- `Option.SetValue` did not mark the option as set, so the value was ignored.
- `HandleResult.OrBlock` returned not handled when its block handled the
  request, and dropped the error of a handled result.
- `HandleResult.AndBlock` now takes a block, which it runs only if needed.
- `BestEffort` and `Notify` ignored a declined request only when the handler
  was synchronous.
- `either.Seq` discarded a left value in its first argument.
- `GetBatch` ignored its tags.
- Resolving a batcher by type returned nothing until the batch had one, and
  could return a batcher of another type.
- The format `/` caused a slice-bounds panic instead of reporting an empty name.
- Type names found by `GoPolymorphism` were remembered for the whole process.
  Each setup now remembers its own.
- A singleton or scoped provider that returned nil, or did not handle a
  request, was never asked again. Only an instance is remembered now.
- `jwks.KeySet` remembered only the first address, so every other address was
  fetched on each use and left a background refresh running.
- **Dispatch could permanently skip handler methods.**  When a method was found
  through an interface or `any`, the one which answered the first callback of a
  type was where every later one started.  A server whose first message had an
  unknown `@type` decoded every later message as a map until restarted.
- An unknown `@type` is reported by name, instead of as `EOF`.
  `api.UnknownTypeIDError` no longer unwraps to the error which caused it.
- A handler which requires principals, such as `principal.Role`, now grants
  access to a subject holding them.  It denied every subject.
- When a handler or provider answers with a type other than the one asked for,
  the panic now says both types instead of being a `reflect.Set` one.
- Publishing no longer gives a handler the same message twice when one of its
  own provider methods, such as one returning `any`, could answer for it.
- Resolving all of a type returns each instance once.  A handler which also
  provides that type, or two providers answering with one pointer, could return
  it several times.  Equal values and repeats within a provided list are kept.
- A server handler or middleware with a dependency which is resolved
  asynchronously is now waited for.  The response was sent empty and the
  handler ran afterwards, racing with the server.
- The server logs why it answered 500 for a handler or middleware.
- `httpsrv.ListenAndServe` uses the `Config` it is given.  It was ignored.
- A function or method with the wrong parameters is no longer accepted as a
  server handler, only to fail on every request.  Nor is middleware which
  declares `next` after a dependency.

## 2.2.1

### Changed

- The `WWW-Authenticate` header no longer tells the client why authentication
  failed.  Its `error_description` is "authentication failed", and the
  authentication middleware logs the cause.
- `password.Map` verifies passwords in constant time.

### Fixed

- Invalid output is no longer accepted when an asynchronous output validator
  rejects it after an asynchronous handler or input validator.
- A synchronous handler's result is no longer lost, or raced on, when an
  asynchronous output validator accepts it.
- Reading a multipart message without `api.Polymorphic` no longer silently
  drops its main part.
- Quotes in `WWW-Authenticate` values are escaped.
- Logging out no longer panics when a password module did not match, which also
  hid the reason a later module failed to log in.
- `auth.WriteWWWAuthenticateHeader` no longer panics on a `login.Error` without
  a cause.

## 2.2.0

### Breaking changes

- The method that finishes a builder is `Build`, not `New`: `HandlesBuilder`,
  `CreatesBuilder`, `ProvidesBuilder`, `ResolvesBuilder`, `AppliesBuilder` and
  the `maps`, `validates` and `authorizes` builders.
- `ProvidesBuilder.Build`, which returned a value, is now `BuildValue`.
- `principal.Parse`, `login.NewFlow` and `NewInferenceHandler` also return an
  error.
- `setup.Builder.Context` returns the errors of invalid handler methods instead
  of panicking.  The context is `nil` when it does.
- In a `multipart/form-data` message the main part is the field named `main`,
  or by the `start` parameter.  Every other field is an ordinary part.  The
  first field is no longer taken as the main part.
- `api.NewStash` returns a `miruken.Handler` instead of a `*Stash`.
- `Scheduler.Sequential` and `http.Router.Route` take a `context.Context`.
- `setup.Options` can no longer be compared with `==`.
- Global filters no longer run on lookups answered by a `Stash` from
  `api.NewStash`, as they don't for values added with `miruken.With`.

### Added

- `promise.PanicError` marks a recovered panic which was not a deliberate error,
  and `promise.Recovered` makes the error for one.
- `setup.Options.ShutdownFailed` is told when a `Bootstrap` fails to shut down.
- A handler or provider may take a `context.Context`.  It is the one supplied
  with `provides.With`, or `context.Background()`.  Cancelling it aborts a
  routed HTTP request and stops a sequential batch.

### Changed

- Dependency lookups answered by a `Stash` no longer use reflection, which cuts
  allocations in `api.Send` and in any resolution once `api.Feature` is
  installed.
- `FilterOptions` are merged without reflection, which cuts allocations on every
  dispatch once a global filter is installed.
- A failed shutdown is logged, or passed to `ShutdownFailed`, instead of
  panicking.  Every `Bootstrap` is waited for, up to `ShutdownTimeout`.
- A callback given to `Promise.OnCancel` after cancellation runs at once.

### Fixed

- An HTTP response no longer carries the details of a panic.  They are logged,
  and the client is told "internal server error".
- A request body which cannot be decoded is answered with 400 instead of 500.
- A message posted to `/publish` is published to every handler.  It was sent
  to one, and was an error when none handled it.
- The HTTP router no longer sends a request after failing to encode it.
- A promise made from a cancelable context no longer holds memory until that
  context ends.
- `Promise.Cancel` no longer panics on a promise from `Resolve`, `Reject` or
  `Defer`.
- A multipart part without a `Content-Type` is read as `text/plain` instead of
  panicking, and a malformed one is an error.
- An unexpected validator failure is returned as an error instead of panicking.
- `Promise.OnCancel` no longer races with cancellation.
