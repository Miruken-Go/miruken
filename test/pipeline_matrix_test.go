package test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/go-logr/logr/funcr"
	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/logs"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/authorizes"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/miruken-go/miruken/v2/validates"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Logging, authorization and validation behave the same stacked on a handler
// however each of them, the handler and its dependencies run.

type (
	pmShape   int
	pmOutcome int

	pmCase struct {
		shape       pmShape
		outcome     pmOutcome
		asyncPolicy bool
		asyncInput  bool
		asyncOutput bool
		ran         bool
	}

	// One command for each shape of handler.
	pmValue  struct{ *pmCase } // returns (result, error)
	pmFuture struct{ *pmCase } // returns a promise

	pmResult struct{ c *pmCase }

	pmDependency struct{ name string }

	// Named apart from authorizes.Required so a handler can declare both.
	pmValidated = validates.Required

	pmHandler        struct{}
	pmRules          struct{}
	pmSyncProvider   struct{}
	pmAsyncProvider  struct{}
	pmFailedProvider struct{}
)

const (
	pmReturns pmShape = iota
	pmPromises
)

const (
	pmSucceeds pmOutcome = iota
	pmDenied
	pmBadInput
	pmFails
	pmBadOutput
)

var errPm = errors.New("handler failed")

func (h *pmHandler) Value(
	_ *struct {
		handles.It
		authorizes.Required
		pmValidated `validates:"output"`
	}, cmd *pmValue,
	_ *pmDependency,
) (*pmResult, error) {
	cmd.ran = true
	if cmd.outcome == pmFails {
		return nil, errPm
	}
	return &pmResult{cmd.pmCase}, nil
}

func (h *pmHandler) Future(
	_ *struct {
		handles.It
		authorizes.Required
		pmValidated `validates:"output"`
	}, cmd *pmFuture,
	_ *pmDependency,
) *promise.Promise[*pmResult] {
	return promise.Then(promise.Resolve(0), func(int) *pmResult {
		cmd.ran = true
		if cmd.outcome == pmFails {
			panic(errPm)
		}
		return &pmResult{cmd.pmCase}
	})
}

func pmLater[T any](async bool, value func() T) *promise.Promise[T] {
	if !async {
		return promise.Resolve(value())
	}
	return promise.Then(promise.Resolve(0), func(int) T { return value() })
}

func pmAllow(c *pmCase) any {
	if c.asyncPolicy {
		return pmLater(true, func() bool { return c.outcome != pmDenied })
	}
	return c.outcome != pmDenied
}

func (r *pmRules) AllowValue(_ *authorizes.It, cmd *pmValue) any {
	return pmAllow(cmd.pmCase)
}

func (r *pmRules) AllowFuture(_ *authorizes.It, cmd *pmFuture) any {
	return pmAllow(cmd.pmCase)
}

func pmValidate(it *validates.It, async, bad bool) *promise.Promise[any] {
	check := func() any {
		if bad {
			it.Outcome().AddError("pm", assert.AnError)
		}
		return nil
	}
	if !async {
		check()
		return nil
	}
	return pmLater(true, check)
}

func (r *pmRules) ValidateValue(
	it *validates.It, cmd *pmValue,
) *promise.Promise[any] {
	return pmValidate(it, cmd.asyncInput, cmd.outcome == pmBadInput)
}

func (r *pmRules) ValidateFuture(
	it *validates.It, cmd *pmFuture,
) *promise.Promise[any] {
	return pmValidate(it, cmd.asyncInput, cmd.outcome == pmBadInput)
}

func (r *pmRules) ValidateResult(
	it *validates.It, result *pmResult,
) *promise.Promise[any] {
	return pmValidate(it, result.c.asyncOutput, result.c.outcome == pmBadOutput)
}

func (p *pmSyncProvider) Dependency(_ *provides.It) *pmDependency {
	return &pmDependency{"sync"}
}

func (p *pmAsyncProvider) Dependency(
	_ *provides.It,
) *promise.Promise[*pmDependency] {
	return pmLater(true, func() *pmDependency { return &pmDependency{"async"} })
}

func TestPipelineMatrix(t *testing.T) {
	var mu sync.Mutex
	var logged []string
	logger := funcr.New(func(prefix, args string) {
		mu.Lock()
		defer mu.Unlock()
		logged = append(logged, prefix+" "+args)
	}, funcr.Options{})
	count := func(msg string) int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, line := range logged {
			if strings.Contains(line, `"msg"="`+msg+`"`) &&
				strings.Contains(line, "pmHandler") {
				n++
			}
		}
		return n
	}

	bools := []bool{false, true}
	for _, provider := range []any{&pmSyncProvider{}, &pmAsyncProvider{}} {
		ctx, err := setup.New(
			logs.Feature(logger),
			validates.Feature(validates.Output),
		).Specs(&pmHandler{}, &pmRules{}, provider).Context()
		require.NoError(t, err)
		h := miruken.BuildUp(ctx, provides.With(security.NewSubject()))

		for shape := pmReturns; shape <= pmPromises; shape++ {
			for outcome := pmSucceeds; outcome <= pmBadOutput; outcome++ {
				for _, asyncPolicy := range bools {
					for _, asyncInput := range bools {
						for _, asyncOutput := range bools {
							c := pmCase{
								shape: shape, outcome: outcome,
								asyncPolicy: asyncPolicy,
								asyncInput:  asyncInput,
								asyncOutput: asyncOutput,
							}
							name := fmt.Sprintf("%T %+v", provider, c)
							mu.Lock()
							logged = nil
							mu.Unlock()
							pmRun(t, name, h, &c)
							if outcome == pmSucceeds {
								assert.Equal(t, 1, count("completed"), name)
								assert.Equal(t, 0, count("failed"), name)
							} else {
								assert.Equal(t, 0, count("completed"), name)
								assert.Equal(t, 1, count("failed"), name)
							}
						}
					}
				}
			}
		}
	}
}

func pmRun(t *testing.T, name string, h miruken.Handler, c *pmCase) {
	t.Helper()
	var command any = &pmValue{c}
	if c.shape == pmPromises {
		command = &pmFuture{c}
	}
	var result *pmResult
	var err error
	func() {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("panicked: %v", r)
			}
		}()
		var pr *promise.Promise[*pmResult]
		result, pr, err = miruken.Execute[*pmResult](h, command)
		if err == nil && pr != nil {
			result, err = pr.Await()
		}
	}()

	var denied *authorizes.AccessDeniedError
	var invalid *validates.Outcome
	switch c.outcome {
	case pmSucceeds:
		if assert.NoError(t, err, name) && assert.NotNil(t, result, name) {
			assert.Same(t, c, result.c, name)
		}
	case pmDenied:
		assert.ErrorAs(t, err, &denied, name)
	case pmBadInput, pmBadOutput:
		assert.ErrorAs(t, err, &invalid, name)
	case pmFails:
		assert.ErrorIs(t, err, errPm, name)
	}
	if c.outcome != pmSucceeds {
		assert.Nil(t, result, name)
	}
	// Nothing runs the handler once access or input is refused.
	assert.Equal(t,
		c.outcome != pmDenied && c.outcome != pmBadInput, c.ran, name)
}
