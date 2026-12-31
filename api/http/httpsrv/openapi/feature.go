package openapi

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/miruken-go/miruken/v2/context"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3gen"
	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/http/httpsrv"
	json2 "github.com/miruken-go/miruken/v2/api/json"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/maps"
	"github.com/miruken-go/miruken/v2/setup"
)

type (
	// Installer configures openapi support.
	Installer struct {
		base            openapi3.T
		policy          miruken.Policy
		extraComponents []any
		surrogates      map[reflect.Type]any
		apiProfiles     map[string]*apiProfile
		apiDocs         map[string]*openapi3.T
		modules         []*debug.Module
	}

	apiProfile struct {
		module        *debug.Module
		schemas       openapi3.Schemas
		requestBodies openapi3.RequestBodies
		responses     openapi3.ResponseBodies
		paths         *openapi3.Paths
		generator     *openapi3gen.Generator
		components    map[reflect.Type]*openapi3.SchemaRef
	}
)

const (
	schemas = "#/components/schemas/"
)

func (i *Installer) Docs() map[string]*openapi3.T {
	return i.apiDocs
}

func (i *Installer) DependsOn() []setup.Feature {
	return []setup.Feature{httpsrv.Feature()}
}

func (i *Installer) Install(b *setup.Builder) error {
	if b.Tag(&featureTag) {
		i.policy = (*handles.It)(nil).Policy()
		i.apiProfiles = make(map[string]*apiProfile)
		b.Observers(i)

		if bi, ok := debug.ReadBuildInfo(); ok {
			if i.modules = bi.Deps; i.modules != nil {
				// sort lexicographically in descending order to
				// match modules with overlapping prefixes.
				slices.SortFunc(i.modules, func(a, b *debug.Module) int {
					return cmp.Compare(b.Path, a.Path)
				})
			}
		}
	}
	return nil
}

func (i *Installer) AfterInstall(
	_ *setup.Builder,
	ctx *context.Context,
) error {
	for _, ap := range i.apiProfiles {
		i.generateExampleJSON(ap, miruken.BuildUp(ctx, api.Polymorphic))
	}
	i.base.OpenAPI = "3.0.0"
	if info := i.base.Info; info == nil {
		i.base.Info = &openapi3.Info{Version: "0.0.0"}
	} else {
		info.Version = "0.0.0"
	}
	i.apiDocs = make(map[string]*openapi3.T, len(i.apiProfiles))
	for path, ap := range i.apiProfiles {
		doc := i.document(path, ap)
		i.apiDocs[path] = &doc
	}
	i.apiProfiles = nil
	i.modules = nil
	return nil
}

// document builds the OpenAPI document of one profile on top of the base.
func (i *Installer) document(path string, ap *apiProfile) openapi3.T {
	doc := i.base
	info := *doc.Info
	info.Title = info.Title + " (" + filepath.Base(path) + ")"
	if mod := ap.module; mod != nil {
		info.Version = mod.Version
	}
	doc.Info = &info
	// The documents must not share, or add to, what the base holds.
	var components openapi3.Components
	if base := doc.Components; base != nil {
		components = *base
	}
	delete(ap.schemas, "")
	components.Schemas = addMissing(
		addMissing(openapi3.Schemas(nil), components.Schemas), ap.schemas)
	components.RequestBodies = addMissing(
		addMissing(openapi3.RequestBodies(nil), components.RequestBodies), ap.requestBodies)
	components.Responses = addMissing(
		addMissing(openapi3.ResponseBodies(nil), components.Responses), ap.responses)
	doc.Components = &components

	paths := openapi3.NewPaths()
	if base := doc.Paths; base != nil {
		paths.Extensions = base.Extensions
		for name, path := range base.Map() {
			paths.Set(name, path)
		}
	}
	for name, path := range ap.paths.Map() {
		if paths.Value(name) == nil {
			paths.Set(name, path)
		}
	}
	doc.Paths = paths
	return doc
}

// addMissing copies the entries of from that into does not already have.
func addMissing[M ~map[string]V, V any](into, from M) M {
	if len(from) == 0 {
		return into
	}
	if into == nil {
		into = make(M, len(from))
	}
	for name, value := range from {
		if _, ok := into[name]; !ok {
			into[name] = value
		}
	}
	return into
}

func (i *Installer) HandlerRuntimeRegistered(
	runtime *miruken.HandlerRuntime,
) {
	for binding := range runtime.BindingsFor(i.policy) {
		if binding.Exported() {
			i.addBinding(runtime, binding)
		}
	}
}

func (i *Installer) addBinding(
	runtime *miruken.HandlerRuntime,
	binding miruken.Binding,
) {
	if inType, ok := binding.Key().(reflect.Type); ok {
		if inType.Kind() == reflect.Pointer {
			inType = inType.Elem()
		}
		spec := runtime.Spec()
		ap := i.apiProfile(spec.PkgPath())
		// The type may already be known as a response, so it is the path
		// which says whether the request has been described.
		schema, inputName, _ := i.generateTypeSchema(ap, inType, false)
		pathName := "/process/" + strings.ToLower(inputName)
		if schema != nil && ap.paths.Value(pathName) == nil {
			requestBody := &openapi3.RequestBodyRef{
				Value: openapi3.NewRequestBody().
					WithDescription("Request to process").
					WithRequired(true).
					WithJSONSchema(openapi3.NewSchema().
						WithPropertyRef("payload", schema)),
			}
			requestName := inputName + "Request"
			ap.requestBodies[requestName] = requestBody

			responseName := "NoResponse"
			if outType := binding.LogicalOutputType(); outType != nil {
				if outType.Kind() == reflect.Pointer {
					outType = outType.Elem()
				}
				if schema, _, _ := i.generateTypeSchema(ap, outType, true); schema != nil {
					response := &openapi3.ResponseRef{
						Value: openapi3.NewResponse().
							WithDescription("Successful Response").
							WithContent(openapi3.NewContentWithJSONSchema(openapi3.NewSchema().
								WithPropertyRef("payload", schema))),
					}
					responseName = inputName + "Response"
					ap.responses[responseName] = response
				}
			}
			path := &openapi3.PathItem{
				Post: &openapi3.Operation{
					OperationID: inputName,
					Description: fmt.Sprintf("Handled by %s", spec),
					RequestBody: &openapi3.RequestBodyRef{
						Ref: "#/components/requestBodies/" + requestName,
					},
					Responses: openapi3.NewResponses(
						openapi3.WithStatus(http.StatusOK, &openapi3.ResponseRef{
							Ref: "#/components/responses/" + responseName,
						}),
						openapi3.WithStatus(http.StatusUnprocessableEntity, &openapi3.ResponseRef{
							Ref: "#/components/responses/ValidationError",
						}),
						openapi3.WithStatus(http.StatusUnauthorized, &openapi3.ResponseRef{
							Ref: "#/components/responses/UnauthorizedError",
						}),
						openapi3.WithStatus(http.StatusForbidden, &openapi3.ResponseRef{
							Ref: "#/components/responses/ForbiddenError",
						}),
						openapi3.WithStatus(http.StatusInternalServerError, &openapi3.ResponseRef{
							Ref: "#/components/responses/GenericError",
						}),
					),
					Tags: []string{inType.PkgPath()},
				},
			}
			ap.paths.Set(pathName, path)
		}
	}
}

func (i *Installer) initializeDefinitions(ap *apiProfile) {
	for _, component := range i.extraComponents {
		schema, name, created := i.generateComponentSchema(ap, component, true)
		if created {
			if _, ok := ap.schemas[name]; !ok {
				ap.schemas[name] = schema
			}
		}
	}
	ap.responses["NoResponse"] = &openapi3.ResponseRef{
		Value: openapi3.NewResponse().
			WithDescription("Empty Response").
			WithContent(openapi3.NewContentWithJSONSchema(openapi3.NewSchema().
				WithProperty("payload", openapi3.NewObjectSchema()))),
	}
	ap.responses["UnauthorizedError"] = &openapi3.ResponseRef{
		Value: openapi3.NewResponse().
			WithDescription("Unauthorized").
			WithContent(openapi3.NewContentWithJSONSchema(openapi3.NewSchema().
				WithProperty("payload", openapi3.NewObjectSchema()))),
	}
	ap.responses["ForbiddenError"] = &openapi3.ResponseRef{
		Value: openapi3.NewResponse().
			WithDescription("Forbidden").
			WithContent(openapi3.NewContentWithJSONSchema(openapi3.NewSchema().
				WithProperty("payload", openapi3.NewObjectSchema()))),
	}
	ap.responses["ValidationError"] = &openapi3.ResponseRef{
		Value: openapi3.NewResponse().
			WithDescription("Validation Error").
			WithContent(openapi3.NewContentWithJSONSchema(openapi3.NewSchema().
				WithPropertyRef("payload", &openapi3.SchemaRef{
					Ref: schemas + "Outcome",
				}))),
	}
	ap.responses["GenericError"] = &openapi3.ResponseRef{
		Value: openapi3.NewResponse().
			WithDescription("Oops ... something went wrong").
			WithContent(openapi3.NewContentWithJSONSchema(openapi3.NewSchema().
				WithPropertyRef("payload", &openapi3.SchemaRef{
					Ref: schemas + "Error",
				}))),
	}
	payload := &openapi3.RequestBodyRef{
		Value: openapi3.NewRequestBody().
			WithDescription("Request to process").
			WithRequired(true).
			WithJSONSchema(openapi3.NewSchema().
				WithProperty("payload", openapi3.NewObjectSchema())),
	}
	tags := []string{reflect.TypeFor[api.Message]().PkgPath()}
	ap.paths.Set("/process", &openapi3.PathItem{
		Post: &openapi3.Operation{
			OperationID: "process",
			RequestBody: payload,
			Responses:   i.standardResponses(),
			Tags:        tags,
		},
	})
	ap.paths.Set("/publish", &openapi3.PathItem{
		Post: &openapi3.Operation{
			OperationID: "publish",
			RequestBody: payload,
			Responses:   i.standardResponses(),
			Tags:        tags,
		},
	})
}

func (i *Installer) standardResponses() *openapi3.Responses {
	return openapi3.NewResponses(
		openapi3.WithStatus(http.StatusOK, &openapi3.ResponseRef{
			Ref: "#/components/responses/NoResponse",
		}),
		openapi3.WithStatus(http.StatusUnprocessableEntity, &openapi3.ResponseRef{
			Ref: "#/components/responses/ValidationError",
		}),
		openapi3.WithStatus(http.StatusUnauthorized, &openapi3.ResponseRef{
			Ref: "#/components/responses/UnauthorizedError",
		}),
		openapi3.WithStatus(http.StatusForbidden, &openapi3.ResponseRef{
			Ref: "#/components/responses/ForbiddenError",
		}),
		openapi3.WithStatus(http.StatusInternalServerError, &openapi3.ResponseRef{
			Ref: "#/components/responses/GenericError",
		}),
	)
}

func (i *Installer) apiProfile(
	pkgPath string,
) *apiProfile {
	if pkgPath == "" {
		return nil
	}
	var module *debug.Module
	for _, mod := range i.modules {
		if strings.HasPrefix(pkgPath, mod.Path) {
			module = mod
			break
		}
	}
	var path string
	if module == nil {
		path = "anonymous"
	} else {
		path = module.Path
	}
	ap, ok := i.apiProfiles[path]
	if !ok {
		ap = &apiProfile{
			module:        module,
			schemas:       make(openapi3.Schemas),
			requestBodies: make(openapi3.RequestBodies),
			responses:     make(openapi3.ResponseBodies),
			paths:         new(openapi3.Paths),
			components:    make(map[reflect.Type]*openapi3.SchemaRef),
		}
		ap.generator = openapi3gen.NewGenerator(
			openapi3gen.SchemaCustomizer(ap.customize),
			openapi3gen.UseAllExportedFields())
		i.initializeDefinitions(ap)
		i.apiProfiles[path] = ap
	}
	return ap
}

func (i *Installer) generateExampleJSON(
	ap *apiProfile,
	handler miruken.Handler,
) {
	for _, schema := range ap.components {
		if example := schema.Value.Example; !isNil(example) {
			if b, _, _, err := maps.Out[[]byte](handler, example, api.ToJSON); err == nil {
				var js map[string]any
				if err := json.Unmarshal(b, &js); err == nil {
					if typ, ok := js["@type"]; ok {
						props := schema.Value.Properties
						if props == nil {
							props = openapi3.Schemas{}
						}
						props["@type"] = &openapi3.SchemaRef{
							Value: &openapi3.Schema{
								Type:    &openapi3.Types{"string"},
								Default: typ,
							}}
					}
				}
				schema.Value.Example = json.RawMessage(b)
			}
		}
	}
}

func (i *Installer) generateTypeSchema(
	ma *apiProfile,
	typ reflect.Type,
	shared bool,
) (*openapi3.SchemaRef, string, bool) {
	var component reflect.Value
	switch typ.Kind() {
	case reflect.Slice:
		component = reflect.MakeSlice(typ, 0, 0)
	default:
		component = reflect.Zero(typ)
	}
	return i.generateComponentSchema(ma, component.Interface(), shared)
}

func (i *Installer) generateComponentSchema(
	ap *apiProfile,
	component any,
	shared bool,
) (*openapi3.SchemaRef, string, bool) {
	if isNil(component) {
		return nil, "", false
	}
	typ := reflect.TypeOf(component)
	if sur, ok := i.surrogates[typ]; ok {
		component = sur
	}
	name := typ.Name()
	kind := typ.Kind()
	list := kind == reflect.Slice || kind == reflect.Array
	var elemTyp reflect.Type
	if list {
		elemTyp = typ.Elem()
		if elemTyp.Kind() == reflect.Pointer {
			elemTyp = elemTyp.Elem()
		}
	}
	if name == "" {
		if list {
			if name = elemTyp.Name(); name != "" {
				name += "Array"
			}
		}
		if name == "" {
			return nil, "", false
		}
	}
	if ref, ok := ap.components[typ]; ok {
		return ref, ap.reuse(ref, shared), false
	}
	name = i.uniqueName(ap, name)
	schema, err := ap.generator.NewSchemaRefForValue(component, ap.schemas)
	if err != nil {
		return nil, "", false
	}
	if list {
		if es, _, _ := i.generateTypeSchema(ap, elemTyp, true); es != nil {
			schema.Value.Items = es
		}
		schema = &openapi3.SchemaRef{
			Value: openapi3.NewObjectSchema().
				WithPropertyRef("@values", schema),
		}
	}
	schema.Value.Example = component
	schemaRef := &openapi3.SchemaRef{
		Ref:   schemas + name,
		Value: schema.Value,
	}
	ap.components[typ] = schemaRef
	if shared {
		ap.schemas[name] = schema
		schema = schemaRef
	}
	return schema, name, true
}

func (i *Installer) uniqueName(
	ap *apiProfile,
	name string,
) string {
	id := 0
	var next = name
	for ap.named(next) {
		id++
		next = name + strconv.Itoa(id)
	}
	return next
}

// reuse returns the name of a schema already generated, listing it when it is
// to be shared: a request's schema is inline until something refers to it.
func (ap *apiProfile) reuse(ref *openapi3.SchemaRef, shared bool) string {
	name := strings.TrimPrefix(ref.Ref, schemas)
	if _, listed := ap.schemas[name]; shared && !listed {
		ap.schemas[name] = &openapi3.SchemaRef{Value: ref.Value}
	}
	return name
}

// named reports whether a schema or a type already has the name.
func (ap *apiProfile) named(name string) bool {
	if _, ok := ap.schemas[name]; ok {
		return true
	}
	for _, ref := range ap.components {
		if ref.Ref == schemas+name {
			return true
		}
	}
	return false
}

func (ap *apiProfile) customize(
	_ string,
	_ reflect.Type,
	_ reflect.StructTag,
	schema *openapi3.Schema,
) error {
	if props := schema.Properties; props != nil {
		for key, scr := range props {
			sc := scr.Value
			// Fix anonymous self-referencing array
			if sc.Type != nil && slices.Contains(*sc.Type, "array") &&
				sc.Items.Value == schema &&
				sc.Items.Ref == schemas {
				sn := "schema" + strconv.Itoa(len(ap.schemas))
				sc.Items.Ref = schemas + sn
				ap.schemas[sn] = &openapi3.SchemaRef{Value: schema}
			}
			camel := stdjson.CamelCaseName(key)
			if camel != key {
				if _, ok := props[camel]; !ok {
					props[camel] = scr
					delete(props, key)
				}
			}
		}
	}
	return nil
}

// ExtraComponents provides additional components to include schemas for.
func ExtraComponents(components ...any) func(*Installer) {
	return func(installer *Installer) {
		installer.extraComponents = append(installer.extraComponents, components...)
	}
}

func Surrogates(surrogates map[reflect.Type]any) func(*Installer) {
	return func(installer *Installer) {
		for typ, example := range surrogates {
			if typ != nil && example != nil {
				installer.surrogates[typ] = example
			}
		}
	}
}

// Feature configures http server support
func Feature(
	base *openapi3.T,
	config ...func(*Installer),
) *Installer {
	installer := &Installer{
		base: *base,
		extraComponents: []any{
			json2.Outcome{
				{
					PropertyName: "PropertyName",
					Errors: []string{
						"Key: 'PropertyName' Error:Field validation for 'PropertyName' failed on the 'required' tag",
					},
				},
			},
			json2.Error{
				Message: "Something bad happened.",
			},
		},
		surrogates: map[reflect.Type]any{
			reflect.TypeFor[api.ConcurrentBatch](): json2.Concurrent{},
			reflect.TypeFor[api.SequentialBatch](): json2.Sequential{},
			reflect.TypeFor[api.ScheduledResult](): stdjson.ScheduledResult{
				stdjson.Either[error, any]{
					Left:  false,
					Value: json.RawMessage("\"success\""),
				},
			},
		},
	}
	for _, configure := range config {
		if configure != nil {
			configure(installer)
		}
	}
	return installer
}

var featureTag byte
