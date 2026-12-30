package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/miruken-go/miruken/v2/validates"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Invalid input and output are rejected however they are validated.

type (
	// order says which steps are asynchronous.
	order struct{ asyncHandler, asyncInput, asyncOutput, badInput, badOutput bool }

	// asyncOrder is placed by a handler which returns a promise.
	asyncOrder struct{ order }

	receipt struct{ order *order }

	orderHandler struct{}

	orderValidator struct{}
)

func (h *orderHandler) Place(_ *handles.It, o *order) *receipt {
	return &receipt{o}
}

func (h *orderHandler) PlaceAsync(
	_ *handles.It, o *asyncOrder,
) *promise.Promise[*receipt] {
	return promise.Then(promise.Resolve(0), func(int) *receipt {
		return &receipt{&o.order}
	})
}

func check(v *validates.It, async, bad bool) *promise.Promise[any] {
	fail := func() {
		if bad {
			v.Outcome().AddError("order", assert.AnError)
		}
	}
	if !async {
		fail()
		return nil
	}
	return promise.Then(promise.Resolve(0), func(int) any {
		fail()
		return nil
	})
}

func (v *orderValidator) Input(it *validates.It, o *order) *promise.Promise[any] {
	return check(it, o.asyncInput, o.badInput)
}

func (v *orderValidator) AsyncInput(
	it *validates.It, o *asyncOrder,
) *promise.Promise[any] {
	return check(it, o.asyncInput, o.badInput)
}

func (v *orderValidator) Output(it *validates.It, r *receipt) *promise.Promise[any] {
	return check(it, r.order.asyncOutput, r.order.badOutput)
}

func TestValidatesOutput(t *testing.T) {
	root, err := setup.New(validates.Feature(validates.Output)).
		Specs(&orderHandler{}, &orderValidator{}).
		Context()
	require.NoError(t, err)

	place := func(o *order) (*receipt, error) {
		var callback any = o
		if o.asyncHandler {
			callback = &asyncOrder{*o}
		}
		r, pr, err := miruken.Execute[*receipt](root, callback)
		if err == nil && pr != nil {
			r, err = pr.Await()
		}
		return r, err
	}

	no := []bool{false, true}
	for _, handler := range no {
		for _, input := range no {
			for _, output := range no {
				o := order{asyncHandler: handler, asyncInput: input, asyncOutput: output}
				t.Run(name(o), func(t *testing.T) {
					valid := o
					r, err := place(&valid)
					assert.NoError(t, err)
					assert.NotNil(t, r, "valid output")

					var outcome *validates.Outcome
					in := o
					in.badInput = true
					_, err = place(&in)
					assert.ErrorAs(t, err, &outcome, "invalid input")

					out := o
					out.badOutput = true
					_, err = place(&out)
					assert.ErrorAs(t, err, &outcome, "invalid output")
				})
			}
		}
	}
}

func name(o order) string {
	kind := map[bool]string{false: "sync", true: "async"}
	return kind[o.asyncHandler] + " handler, " + kind[o.asyncInput] +
		" input, " + kind[o.asyncOutput] + " output"
}
