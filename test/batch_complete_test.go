package test

import (
	"context"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

// Work started in an async batch can still be running as the batch completes.
func TestBatchCompletesWhileWorkIsRunning(t *testing.T) {
	handler, err := setup.New().Context()
	require.NoError(t, err)

	for range 50 {
		_, err := miruken.BatchAsync(handler,
			func(batch miruken.Handler) *promise.Promise[any] {
				return promise.New(context.Background(),
					func(resolve func(any), _ func(error), _ func(func())) {
						for range 20 {
							miruken.GetBatch[*SmsBatcher](batch)
						}
						resolve(nil)
					})
			}).Await()
		require.NoError(t, err)
	}
}
