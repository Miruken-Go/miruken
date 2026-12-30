// Package context is miruken's tree of scopes.  A Context is a Handler with a
// lifetime: it has children, is ended and disposed, and holds the instances of
// Scoped providers.
//
// It is unrelated to the standard library's context package.  For cancellation,
// a handler takes a standard context.Context parameter.
package context
