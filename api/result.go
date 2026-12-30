package api

import "github.com/miruken-go/miruken/v2/either"

// Failure returns a new failed result.
func Failure[R any](val error) either.Monad[error, R] {
	return either.Left[R](val)
}

// Success returns a new successful result.
func Success[R any](val R) either.Monad[error, R] {
	return either.Right[error](val)
}
