package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

// SmsBatcher is a second kind of batcher, beside EmailBatcher.
type SmsBatcher struct{ sent int }

func (s *SmsBatcher) CompleteBatch(
	miruken.Handler,
) (any, *promise.Promise[any], error) {
	return s.sent, nil, nil
}

type unmade interface {
	CompleteBatch(miruken.Handler) (any, *promise.Promise[any], error)
}

func inBatch(t *testing.T, use func(miruken.Handler), tags ...any) {
	t.Helper()
	handler, err := setup.New(api.Feature()).Specs(&EmailHandler{}).Context()
	require.NoError(t, err)
	_, err = miruken.Batch(handler, use, tags...).Await()
	require.NoError(t, err)
}

func TestGetBatchHonorsTags(t *testing.T) {
	inBatch(t, func(batch miruken.Handler) {
		require.Nil(t, miruken.GetBatch[*SmsBatcher](batch, "email"))
		require.Nil(t, miruken.GetBatch[*SmsBatcher](batch, "sms", "email"))
		require.NotNil(t, miruken.GetBatch[*SmsBatcher](batch, "sms"))
	}, "sms")
}

func TestBatcherCanBeResolvedByType(t *testing.T) {
	inBatch(t, func(batch miruken.Handler) {
		first, _, ok, err := provides.Type[*SmsBatcher](batch)
		require.NoError(t, err)
		require.True(t, ok, "resolving adds the batcher")
		require.Same(t, first, miruken.GetBatch[*SmsBatcher](batch))
	})
}

func TestBatcherResolvesToItsOwnType(t *testing.T) {
	inBatch(t, func(batch miruken.Handler) {
		email := miruken.GetBatch[*EmailBatcher](batch)
		sms, _, ok, err := provides.Type[*SmsBatcher](batch)
		require.NoError(t, err)
		require.True(t, ok)
		require.NotNil(t, sms)
		require.Same(t, sms, miruken.GetBatch[*SmsBatcher](batch))
		require.Same(t, email, miruken.GetBatch[*EmailBatcher](batch))
	})
}

func TestGetBatchOfAnAbsentInterface(t *testing.T) {
	inBatch(t, func(batch miruken.Handler) {
		require.Nil(t, miruken.GetBatch[unmade](batch))
	})
}
