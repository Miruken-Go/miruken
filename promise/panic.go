package promise

import (
	"errors"
	"fmt"
	"runtime"
)

// PanicError is a recovered panic which was not a deliberate error: a
// runtime.Error, or a value which is not an error.  Its details are for the
// application, not for whoever called it remotely.
type PanicError struct {
	Value any
}

func (e PanicError) Error() string {
	return fmt.Sprintf("%+v", e.Value)
}

func (e PanicError) Unwrap() error {
	err, _ := e.Value.(error)
	return err
}

// Recovered returns the error for a value returned by recover.  An error
// panicked with on purpose is returned as it is.
func Recovered(value any) error {
	if err, ok := value.(error); ok {
		if _, unexpected := errors.AsType[runtime.Error](err); !unexpected {
			return err
		}
	}
	return PanicError{value}
}
