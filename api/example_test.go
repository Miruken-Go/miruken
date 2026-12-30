package api_test

import (
	"context"
	"fmt"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
)

type (
	AddNumbers struct{ A, B int }

	Calculator struct{}

	Shipper struct{}

	Ship struct{ Order string }

	userKey struct{}
)

func (c *Calculator) Add(_ *handles.It, add AddNumbers) int {
	return add.A + add.B
}

// Ship takes a context.Context for cancellation and request values.
//
//nolint:revive // handler parameter order
func (s *Shipper) Ship(_ *handles.It, ship Ship, ctx context.Context) {
	fmt.Println("shipping", ship.Order, "for", ctx.Value(userKey{}))
}

// Send expects a response.
func ExampleSend() {
	root, err := setup.New(api.Feature()).Specs(&Calculator{}).Context()
	if err != nil {
		fmt.Println(err)
		return
	}
	defer root.Dispose()

	sum, _, err := api.Send[int](root, AddNumbers{2, 3})
	fmt.Println(sum, err)
	// Output: 5 <nil>
}

// A context supplied to a call reaches the handlers it runs.
func ExamplePost_context() {
	root, err := setup.New(api.Feature()).Specs(&Shipper{}).Context()
	if err != nil {
		fmt.Println(err)
		return
	}
	defer root.Dispose()

	ctx := context.WithValue(context.Background(), userKey{}, "Ada")
	handler := miruken.BuildUp(root, provides.With(ctx))

	_, err = api.Post(handler, Ship{"order-1"})
	fmt.Println(err)
	// Output:
	// shipping order-1 for Ada
	// <nil>
}
