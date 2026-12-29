package httpsrv

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/textproto"
	"runtime"
	"slices"
	"strings"

	"github.com/go-logr/logr"
	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/args"
	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/internal/seq"
	"github.com/miruken-go/miruken/v2/maps"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/timewasted/go-accept-headers"
)

// PolyHandler is a Handler for processing polymorphic http requests.
type PolyHandler struct {
	logger logr.Logger
}

func (a *PolyHandler) Constructor(
	_ *struct{ args.Optional }, logger logr.Logger,
) {
	if logger == a.logger {
		a.logger = logr.Discard()
	} else {
		a.logger = logger
	}
}

func (a *PolyHandler) ServeHTTP(
	w http.ResponseWriter,
	r *http.Request,
	h miruken.Handler,
) {
	defer a.handlePanic(w)

	accepted, from, publish := a.acceptRequest(w, r)
	if !accepted {
		return
	}

	h = miruken.BuildUp(h, api.Polymorphic, provides.With(r.Context()))

	msg, _, _, err := maps.Out[api.Message](h, r.Body, from)
	if err != nil {
		a.encodeError(err, http.StatusUnsupportedMediaType, w, h)
		return
	}

	payload := msg.Payload
	if payload == nil {
		http.Error(w, "400 missing payload", http.StatusBadRequest)
		return
	}

	if c, ok := payload.(api.Content); ok {
		if payload = c.Body(); internal.IsNil(payload) {
			http.Error(w, "400 missing content body", http.StatusBadRequest)
			return
		}
		h = miruken.BuildUp(h, provides.With(c))
	}

	if publish {
		if pv, err := api.Publish(h, payload); err != nil {
			a.encodeError(err, 0, w, h)
		} else if pv == nil {
			a.encodeResult(nil, r, w, h)
		} else if _, err = pv.Await(); err == nil {
			a.encodeResult(nil, r, w, h)
		} else {
			a.encodeError(err, 0, w, h)
		}
	} else {
		if res, pr, err := api.Send[any](h, payload); err != nil {
			a.encodeError(err, 0, w, h)
		} else if pr == nil {
			a.encodeResult(res, r, w, h)
		} else if res, err = pr.Await(); err == nil {
			a.encodeResult(res, r, w, h)
		} else {
			a.encodeError(err, 0, w, h)
		}
	}
}

func (a *PolyHandler) acceptRequest(
	w http.ResponseWriter,
	r *http.Request,
) (accepted bool, format *maps.Format, publish bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "405 method not allowed", http.StatusMethodNotAllowed)
		return
	}
	contentType := r.Header.Get("Content-Type")
	if contentType == "" {
		http.Error(w, "400 missing 'Content-Type' header", http.StatusBadRequest)
		return
	}
	format, err := api.ParseMediaType(contentType, maps.DirectionFrom)
	if err != nil {
		http.Error(w, "415 invalid 'Content-Type' header", http.StatusUnsupportedMediaType)
		return
	}
	path := r.RequestURI
	switch {
	case path == "/process" || strings.HasPrefix(path, "/process/"):
		accepted = true
		publish = false
	case path == "/publish" || strings.HasPrefix(path, "/publish/"):
		accepted = true
		publish = false
	default:
		http.Error(w, "404 not found", http.StatusNotFound)
	}
	return
}

//nolint:cyclop // runs on every dispatch or request; kept whole for speed
func (a *PolyHandler) encodeResult(
	result any,
	r *http.Request,
	w http.ResponseWriter,
	handler miruken.Handler,
) {
	header := w.Header()
	var formats []*maps.Format
	if content, ok := result.(api.Content); ok {
		if format, err := api.ParseMediaType(content.MediaType(), maps.DirectionTo); err == nil {
			formats = []*maps.Format{format}
			if wb, ok := content.(interface{ WriteBody() any }); ok {
				result = wb.WriteBody()
			} else {
				result = content.Body()
			}
		} else {
			a.encodeError(err, 0, w, handler)
			return
		}
		api.MergeHeader(textproto.MIMEHeader(header), content.Metadata())
	} else if hdr := r.Header.Get("Accept"); hdr != "" {
		if fs := accept.Parse(hdr); len(fs) > 0 {
			formats = slices.Collect(seq.Map(slices.Values(fs), formatAccept))
		}
	}
	if len(formats) == 0 {
		formats = []*maps.Format{api.ToJSON}
	}
	msg := api.Message{Payload: result}
	if len(formats) == 1 && formats[0].Rule() == maps.FormatRuleEquals {
		format := formats[0]
		header.Set("Content-Type", format.Name())
		if _, _, err := maps.Into(handler, msg, new(io.Writer(w)), format); err != nil {
			a.encodeError(err, http.StatusNotAcceptable, w, handler)
		}
	} else {
		for i, format := range formats {
			var b bytes.Buffer
			if _, m, err := maps.Into(handler, msg, new(io.Writer(&b)), format); err == nil {
				var contentType string
				if format.Rule() == maps.FormatRuleEquals {
					contentType = api.FormatMediaType(format)
				} else if match := m.Matched(); match != nil {
					contentType = api.FormatMediaType(match)
				} else {
					w.WriteHeader(http.StatusNotAcceptable)
					return
				}
				header.Set("Content-Type", contentType)
				if _, werr := w.Write(b.Bytes()); werr != nil {
					a.logger.Error(werr, "unable to write response")
					w.WriteHeader(http.StatusInternalServerError)
				}
				break
			} else if i == len(formats)-1 {
				a.encodeError(err, http.StatusNotAcceptable, w, handler)
			}
		}
	}
}

func (a *PolyHandler) encodeError(
	err error,
	notHandledStatusCode int,
	w http.ResponseWriter,
	handler miruken.Handler,
) {
	if notHandledStatusCode > 0 {
		if _, ok := errors.AsType[*miruken.NotHandledError](err); ok {
			w.WriteHeader(notHandledStatusCode)
			return
		}
	}
	w.Header().Set("Content-Type", api.ToJSON.Name())
	statusCode := http.StatusInternalServerError
	handler = miruken.BuildUp(handler, miruken.BestEffort)
	if sc, _, _, e := maps.Out[int](handler, err, toStatusCode); sc != 0 && e == nil {
		statusCode = sc
	}
	w.WriteHeader(statusCode)
	msg := api.Message{Payload: err}
	if _, _, err := maps.Into(handler, msg, new(io.Writer(w)), api.ToJSON); err != nil {
		a.logger.Error(err, "unable to write error response")
	}
}

func formatAccept(a accept.Accept) *maps.Format {
	var sb strings.Builder
	if a.Subtype == "*" {
		if a.Type == "*" {
			return maps.To("*", a.Extensions)
		}
		sb.WriteString("/")
	}
	sb.WriteString(a.Type)
	if a.Subtype != "*" {
		sb.WriteString("/")
		sb.WriteString(a.Subtype)
	} else {
		sb.WriteString("//")
	}
	return maps.To(sb.String(), a.Extensions)
}

func (a *PolyHandler) handlePanic(w http.ResponseWriter) {
	if r := recover(); r != nil {
		err, _ := r.(error)
		buf := make([]byte, 2048)
		n := runtime.Stack(buf, false)
		buf = buf[:n]
		msg := fmt.Sprintf("%v", r)
		a.logger.Error(err, "recovering from http panic", "stack", string(buf))
		http.Error(w, msg, http.StatusInternalServerError)
	}
}

var toStatusCode = maps.To("http:status-code", nil)
