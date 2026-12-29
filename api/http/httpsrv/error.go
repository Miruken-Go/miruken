package httpsrv

import (
	"encoding/json"
	"net/http"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/args"
	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/maps"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/authorizes"
	"github.com/miruken-go/miruken/v2/validates"
)

// StatusCodeMapper maps errors into a corresponding http status code.
type StatusCodeMapper struct{}

func (s *StatusCodeMapper) NotHandled(
	_ *struct {
		maps.It
		maps.Format `to:"http:status-code"`
	  }, _ *miruken.NotHandledError,
) int {
	return http.StatusNotFound
}

func (s *StatusCodeMapper) UnknownTypeId(
	_ *struct {
		maps.It
		maps.Format `to:"http:status-code"`
	  }, _ *api.UnknownTypeIdError,
) int {
	return http.StatusBadRequest
}

func (s *StatusCodeMapper) Validation(
	_ *struct {
		maps.It
		maps.Format `to:"http:status-code"`
	  }, _ *validates.Outcome,
) int {
	return http.StatusUnprocessableEntity
}

func (s *StatusCodeMapper) AccessDenied(
	_ *struct {
		maps.It
		maps.Format `to:"http:status-code"`
	  }, _ *authorizes.AccessDeniedError,
	_ *struct{ args.Optional }, subject security.Subject,
) int {
	if internal.IsNil(subject) || !subject.Authenticated() {
		return http.StatusUnauthorized
	}
	return http.StatusForbidden
}

func (s *StatusCodeMapper) JsonSyntax(
	_ *struct {
		maps.It
		maps.Format `to:"http:status-code"`
	  }, _ *json.SyntaxError,
) int {
	return http.StatusBadRequest
}
