package test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/miruken-go/miruken/api/http/httpsrv/openapi/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

// Pet, Owner, Toy and Bone are each accepted by one handler and returned by
// another, so whichever is seen first, the other use must still be described.
type (
	Pet     struct{ Name string }
	Owner   struct{ Name string }
	Toy     struct{ Name string }
	Bone    struct{ Name string }
	PetShop struct{}
)

func (PetShop) Find(_ *handles.It, _ Owner) Pet  { return Pet{} }
func (PetShop) Adopt(_ *handles.It, _ Pet) Owner { return Owner{} }
func (PetShop) Play(_ *handles.It, _ Toy) Bone   { return Bone{} }
func (PetShop) Chew(_ *handles.It, _ Bone) Toy   { return Toy{} }

func documents(t *testing.T, base *openapi3.T) map[string]*openapi3.T {
	t.Helper()
	installer := openapi.Feature(base)
	ctx, err := setup.New(TestFeature, stdjson.Feature(), installer).
		Specs(&api.GoPolymorphism{}, &PetShop{}).
		Context()
	require.NoError(t, err)
	t.Cleanup(func() { ctx.End(nil) })
	return installer.Docs()
}

func TestDocumentsDescribeEveryUseOfAType(t *testing.T) {
	// Bindings are visited in map order, so repeat to meet different orders.
	for range 20 {
		doc := documents(t, &openapi3.T{Info: &openapi3.Info{}})["anonymous"]
		for _, name := range []string{"pet", "owner", "toy", "bone"} {
			require.NotNil(t, doc.Paths.Value("/process/"+name), "endpoint for %s", name)
		}

		js, err := json.Marshal(doc)
		require.NoError(t, err)
		refs := regexp.MustCompile(`#/components/schemas/(\w+)`)
		for _, ref := range refs.FindAllStringSubmatch(string(js), -1) {
			require.Contains(t, doc.Components.Schemas, ref[1], "dangling reference")
		}
	}
}

func TestDocumentsDoNotShareTheBase(t *testing.T) {
	base := &openapi3.T{
		Info:  &openapi3.Info{},
		Paths: openapi3.NewPaths(openapi3.WithPath("/health", &openapi3.PathItem{})),
		Components: &openapi3.Components{
			SecuritySchemes: openapi3.SecuritySchemes{
				"key": {Value: openapi3.NewSecurityScheme()},
			},
		},
	}
	docs := documents(t, base)

	for path, doc := range docs {
		require.NotNil(t, doc.Paths.Value("/health"), "%s keeps the base paths", path)
		require.Contains(t, doc.Components.SecuritySchemes, "key")
		require.Equal(t, path == "anonymous",
			doc.Paths.Value("/process/pet") != nil, "endpoints of %s", path)
		require.Equal(t, path == "anonymous",
			doc.Components.Schemas["Pet"] != nil, "schemas of %s", path)
	}
	require.Equal(t, 1, base.Paths.Len(), "the base is not modified")
	require.Empty(t, base.Components.Schemas, "the base is not modified")
}

func TestDocumentIsServedForTheRequestHost(t *testing.T) {
	docs := documents(t, &openapi3.T{Info: &openapi3.Info{}})
	handler := openapi.Handler(docs, false)

	for _, host := range []string{"first.example", "second.example", "first.example"} {
		req := httptest.NewRequest(http.MethodGet, "/openapi?mod=anonymous", http.NoBody)
		req.Host = host
		rec := httptest.NewRecorder()
		handler(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
		require.True(t, strings.Contains(rec.Body.String(), `"http://`+host+`"`))
	}
	require.Empty(t, docs["anonymous"].Servers, "serving does not change the document")
}
