package test

import (
	http2 "net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/http"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unencodable cannot be written as JSON.
type unencodable struct{ Done chan struct{} }

func TestRouterDoesNotSendWhatItCannotEncode(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http2.HandlerFunc(
		func(w http2.ResponseWriter, _ *http2.Request) {
			requests.Add(1)
			w.WriteHeader(http2.StatusInternalServerError)
		}))
	defer srv.Close()

	handler, err := setup.New(http.Feature(), stdjson.Feature()).
		Specs(&api.GoPolymorphism{}).
		Context()
	require.NoError(t, err)

	_, pr, err := api.Send[any](handler,
		api.RouteTo(unencodable{}, srv.URL))
	require.NoError(t, err)
	require.NotNil(t, pr)
	_, err = pr.Await()
	require.Error(t, err)

	// The promise is rejected before the router is done, so give a request
	// time to arrive.
	assert.Never(t, func() bool { return requests.Load() > 0 },
		200*time.Millisecond, 10*time.Millisecond)
}
