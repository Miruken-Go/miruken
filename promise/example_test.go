package promise_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/miruken-go/miruken/v2/promise"
)

func ExampleThen() {
	p := promise.New(context.Background(),
		func(resolve func(int), _ func(error), _ func(func())) {
			resolve(21)
		})

	v, err := promise.Then(p, func(i int) int { return i * 2 }).Await()
	fmt.Println(v, err)
	// Output: 42 <nil>
}

// Canceling the context cancels the promise and those made from it.
func ExampleNew_cancel() {
	ctx, cancel := context.WithCancel(context.Background())
	p := promise.New(ctx,
		func(_ func(int), _ func(error), _ func(func())) {
			<-ctx.Done()
		})

	cancel()
	_, err := p.Await()
	fmt.Println(errors.Is(err, context.Canceled))
	// Output: true
}
