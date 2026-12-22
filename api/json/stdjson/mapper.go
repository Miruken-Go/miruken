package stdjson

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"strings"

	"github.com/miruken-go/miruken"
	"github.com/miruken-go/miruken/api"
	"github.com/miruken-go/miruken/args"
	"github.com/miruken-go/miruken/internal"
	"github.com/miruken-go/miruken/maps"
)

type (
	// Options provide options for controlling JSON encoding.
	Options struct {
		Prefix     string
		Indent     string
		EscapeHTML miruken.Option[bool]
		// KeyNaming rewrites object member names when encoding.
		KeyNaming KeyNaming
	}

	// KeyNaming maps a Go-style member name to its JSON name.
	KeyNaming func(string) string

	// Mapper formats to and from JSON using encoding/json/v2.
	Mapper struct{}
)

var (
	// CamelCase directs the JSON encoding of keys to use camelcase notation.
	CamelCase = miruken.Options(Options{
		KeyNaming: camelCase,
	})

	// decodeOptions makes member matching case-insensitive so that names
	// rewritten by a KeyNaming (e.g. CamelCase) still round-trip into
	// untagged Go fields.
	decodeOptions = json.MatchCaseInsensitiveNames(true)

	// encodeDefaults keeps nil slices and maps distinguishable from empty
	// ones on the wire so values round-trip faithfully, and sorts map keys
	// so output is deterministic.
	encodeDefaults = json.JoinOptions(
		json.FormatNilSliceAsNull(true),
		json.FormatNilMapAsNull(true),
		json.Deterministic(true))
)

func (m *Mapper) ToJson(
	_ *struct {
		maps.Format `to:"application/json"`
	}, it *maps.It,
	_ *struct {
		args.Optional
		args.FromOptions
	}, options Options,
	_ *struct {
		args.Optional
		args.FromOptions
	}, apiOptions api.Options,
	ctx miruken.HandleContext,
) (js any, err error) {
	switch t := it.Target().(type) {
	case *[]byte:
		return marshal(it, t, &options, &apiOptions, ctx.Composer)
	case *io.Writer:
		if internal.IsNil(*t) {
			*t = new(bytes.Buffer)
		}
		if err = encode(it, *t, &options, &apiOptions, ctx.Composer); err == nil {
			js = *t
		}
	}
	return
}

func (m *Mapper) FromBytes(
	_ *struct {
		maps.Format `from:"application/json"`
	}, byt []byte,
	_ *struct {
		args.Optional
		args.FromOptions
	}, options Options,
	_ *struct {
		args.Optional
		args.FromOptions
	}, apiOptions api.Options,
	maps *maps.It,
	ctx miruken.HandleContext,
) (any, error) {
	return unmarshal(maps, byt, &options, &apiOptions, ctx.Composer)
}

func (m *Mapper) FromReader(
	_ *struct {
		maps.Format `from:"application/json"`
	}, reader io.Reader,
	_ *struct {
		args.Optional
		args.FromOptions
	}, options Options,
	_ *struct {
		args.Optional
		args.FromOptions
	}, apiOptions api.Options,
	maps *maps.It,
	ctx miruken.HandleContext,
) (any, error) {
	return decode(maps, reader, &options, &apiOptions, ctx.Composer)
}

// encodeOptions translates Options into v2 encoding options.
func (o *Options) encodeOptions() (json.Options, error) {
	opts := []json.Options{encodeDefaults}
	if len(o.Prefix) > 0 {
		if !isSpace(o.Prefix) {
			return nil, fmt.Errorf("stdjson: Prefix %q must contain only spaces or tabs", o.Prefix)
		}
		opts = append(opts, jsontext.WithIndentPrefix(o.Prefix))
	}
	if len(o.Indent) > 0 {
		if !isSpace(o.Indent) {
			return nil, fmt.Errorf("stdjson: Indent %q must contain only spaces or tabs", o.Indent)
		}
		opts = append(opts, jsontext.WithIndent(o.Indent))
	}
	if o.EscapeHTML.Set() {
		opts = append(opts, jsontext.EscapeForHTML(o.EscapeHTML.Value()))
	}
	return json.JoinOptions(opts...), nil
}

func isSpace(s string) bool {
	return strings.Trim(s, " \t") == ""
}

// source wraps src so that polymorphism is honored when requested.
func source(
	src any,
	options *Options,
	apiOptions *api.Options,
	composer miruken.Handler,
) any {
	if apiOptions.Polymorphism == miruken.Set(api.PolymorphismRoot) {
		return &typeContainer{
			v:        src,
			typInfo:  apiOptions.TypeInfoFormat,
			naming:   options.KeyNaming,
			composer: composer,
		}
	}
	return src
}

func marshal(
	it *maps.It,
	byt *[]byte,
	options *Options,
	apiOptions *api.Options,
	composer miruken.Handler,
) ([]byte, error) {
	src := it.Source()
	it.TargetForWrite()
	var err error
	if src = source(src, options, apiOptions, composer); options.KeyNaming != nil {
		if _, ok := src.(*typeContainer); !ok {
			if *byt, err = marshalLeaf(src, options.KeyNaming); err == nil {
				// formatting is applied after renaming
				*byt, err = reformat(*byt, options)
			}
			return *byt, err
		}
	}
	var opts json.Options
	if opts, err = options.encodeOptions(); err != nil {
		return nil, err
	}
	*byt, err = json.Marshal(src, opts)
	return *byt, err
}

func unmarshal(
	maps *maps.It,
	byt []byte,
	options *Options,
	apiOptions *api.Options,
	composer miruken.Handler,
) (target any, err error) {
	target = maps.TargetForWrite()
	if apiOptions.Polymorphism == miruken.Set(api.PolymorphismRoot) {
		tc := typeContainer{v: target, composer: composer, naming: options.KeyNaming}
		err = json.Unmarshal(byt, &tc, decodeOptions)
	} else {
		err = json.Unmarshal(byt, target, decodeOptions)
	}
	return
}

func encode(
	it *maps.It,
	writer io.Writer,
	options *Options,
	apiOptions *api.Options,
	composer miruken.Handler,
) error {
	it.TargetForWrite()
	src := source(it.Source(), options, apiOptions, composer)
	_, poly := src.(*typeContainer)
	opts, err := options.encodeOptions()
	if err != nil {
		return err
	}
	if !poly && options.KeyNaming == nil {
		return json.MarshalWrite(writer, src, opts)
	}
	var byt []byte
	if poly {
		byt, err = json.Marshal(src, opts)
	} else if byt, err = marshalLeaf(src, options.KeyNaming); err == nil {
		byt, err = reformat(byt, options)
	}
	if err == nil {
		_, err = writer.Write(byt)
	}
	return err
}

func decode(
	it *maps.It,
	reader io.Reader,
	options *Options,
	apiOptions *api.Options,
	composer miruken.Handler,
) (target any, err error) {
	target = it.TargetForWrite()
	if apiOptions.Polymorphism == miruken.Set(api.PolymorphismRoot) {
		tc := typeContainer{v: target, composer: composer, naming: options.KeyNaming}
		err = json.UnmarshalRead(reader, &tc, decodeOptions)
	} else {
		err = json.UnmarshalRead(reader, target, decodeOptions)
	}
	return
}

// reformat applies indentation and escaping options to already encoded JSON.
func reformat(byt []byte, options *Options) ([]byte, error) {
	opts, err := options.encodeOptions()
	if err != nil {
		return nil, err
	}
	v := jsontext.Value(bytes.Clone(byt))
	if err := v.Format(opts); err != nil {
		return nil, err
	}
	return v, nil
}
