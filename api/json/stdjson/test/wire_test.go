package test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/maps"
	"github.com/miruken-go/miruken/v2/setup"
)

// The wire format peers and browsers already depend on.
func TestJsonWireFormat(t *testing.T) {
	handler, err := setup.New(stdjson.Feature()).Context()
	require.NoError(t, err)

	type private struct{ hidden int }

	for name, test := range map[string]struct {
		value any
		json  string
	}{
		"html is escaped": {"<a>&", `"\u003ca\u003e\u0026"`},
		"duration":        {struct{ D time.Duration }{time.Second}, `{"D":1000000000}`},
		"unexported only": {private{1}, `{}`},
		"byte array":      {struct{ A [3]byte }{[3]byte{1, 2, 3}}, `{"A":[1,2,3]}`},
		"omitempty zeros": {
			struct {
				I int  `json:"i,omitempty"`
				B bool `json:"b,omitempty"`
			}{},
			`{}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, _, _, err := maps.Out[[]byte](handler, test.value, api.ToJSON)

			require.NoError(t, err)
			require.Equal(t, test.json, string(b))
		})
	}
}
