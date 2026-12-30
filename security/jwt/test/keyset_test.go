package test

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/miruken-go/miruken/security/jwt/v2/jwks"
	"github.com/stretchr/testify/require"
)

func TestKeySetFetchesEachAddressOnce(t *testing.T) {
	var lock sync.Mutex
	fetches := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			lock.Lock()
			defer lock.Unlock()
			fetches[r.URL.Path]++
			_, _ = w.Write([]byte(`{"keys":[]}`))
		}))
	defer server.Close()

	keys := &jwks.KeySet{}
	for range 3 {
		for _, path := range []string{"/first", "/second", "/third"} {
			_, err := keys.At(server.URL + path).Await()
			require.NoError(t, err)
		}
	}

	lock.Lock()
	defer lock.Unlock()
	require.Equal(t, map[string]int{"/first": 1, "/second": 1, "/third": 1}, fetches)
}
