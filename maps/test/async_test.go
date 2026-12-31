package test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/miruken-go/miruken/v2/maps"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

var errNegative = errors.New("negative")

// numberNames names numbers through a promise.
type numberNames struct{}

func (numberNames) Name(_ *maps.It, i int) *promise.Promise[string] {
	if i < 0 {
		return promise.Reject[string](errNegative)
	}
	return promise.Resolve(fmt.Sprint("n", i))
}

func TestAsyncMapping(t *testing.T) {
	ctx, err := setup.New().Specs(&numberNames{}).Context()
	require.NoError(t, err)

	for _, source := range [][]int{{1}, {1, 2, 3}} {
		_, pending, err := maps.All[string](ctx, source)
		require.NoError(t, err)
		names, err := pending.Await()
		require.NoError(t, err)
		require.Len(t, names, len(source))
		require.Equal(t, fmt.Sprint("n", source[len(source)-1]), names[len(source)-1])
	}
	_, pending, err := maps.All[string](ctx, []int{1, -1, 3})
	require.NoError(t, err)
	_, err = pending.Await()
	require.ErrorIs(t, err, errNegative)

	_, out, _, err := maps.Out[string](ctx, 7)
	require.NoError(t, err)
	name, err := out.Await()
	require.NoError(t, err)
	require.Equal(t, "n7", name)

	var into string
	done, _, err := maps.Into(ctx, 8, &into)
	require.NoError(t, err)
	_, err = done.Await()
	require.NoError(t, err)
	require.Equal(t, "n8", into)

	var target any = new(string)
	done, _, err = maps.Into(ctx, 9, &target)
	require.NoError(t, err)
	_, err = done.Await()
	require.NoError(t, err)
	require.Equal(t, "n9", *target.(*string))
}
