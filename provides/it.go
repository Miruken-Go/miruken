package provides

import (
	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/promise"
)

type (
	It      = miruken.Provides
	Builder = miruken.ProvidesBuilder
	Single  = miruken.Single
	Strict  = miruken.Strict
	Init    = miruken.Init
	NoInfer = miruken.NoInfer
)

var (
	With     = miruken.With
	New      = miruken.NewProvider
	Explicit = miruken.Explicit
)

func Type[T any](
	handler miruken.Handler,
	constraints ...any,
) (T, *promise.Promise[T], bool, error) {
	return miruken.Resolve[T](handler, constraints...)
}

func Key[T any](
	handler miruken.Handler,
	key any,
	constraints ...any,
) (T, *promise.Promise[T], bool, error) {
	return miruken.ResolveKey[T](handler, key, constraints...)
}

func All[T any](
	handler miruken.Handler,
	constraints ...any,
) ([]T, *promise.Promise[[]T], error) {
	return miruken.ResolveAll[T](handler, constraints...)
}
