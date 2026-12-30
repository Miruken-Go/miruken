package test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miruken-go/miruken/v2/promise"

	"github.com/miruken-go/miruken/v2"
	mc "github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/suite"
)

//go:generate $GOPATH/bin/miruken -tests

type (
	Foo struct{}
	Bar struct{}
	Baz struct{}
)

type MultiHandler struct {
	foo Foo
	bar Bar
}

func (h *MultiHandler) HandleFoo(
	_ *handles.It, _ *Foo,
	composer miruken.Handler,
) error {
	composer.Handle(new(Bar), false, nil)
	return nil
}

func (h *MultiHandler) HandleBar(
	_ *handles.It, _ *Bar,
) miruken.HandleResult {
	return miruken.Handled
}

type EverythingHandler struct{}

func (h *EverythingHandler) HandleEverything(
	_ *handles.It, callback any,
) miruken.HandleResult {
	switch callback.(type) {
	case *Foo:
		return miruken.Handled
	default:
		return miruken.NotHandled
	}
}

type MyBootstrap struct {
}

func (b *MyBootstrap) Startup(
	ctx context.Context,
	_ miruken.Handler,
) *promise.Promise[struct{}] {
	return promise.Delay[struct{}](ctx, 5*time.Millisecond)
}

func (b *MyBootstrap) Shutdown(
	ctx context.Context,
) *promise.Promise[struct{}] {
	return promise.Delay[struct{}](ctx, 5*time.Millisecond)
}

// FailingBootstrap fails to shut down.
type FailingBootstrap struct{}

func (b *FailingBootstrap) Constructor() {}

func (b *FailingBootstrap) Startup(
	context.Context, miruken.Handler,
) *promise.Promise[struct{}] {
	return promise.Empty()
}

func (b *FailingBootstrap) Shutdown(
	context.Context,
) *promise.Promise[struct{}] {
	return promise.RejectEmpty(errors.New("cannot close"))
}

// SlowBootstrap takes a while to shut down.
type SlowBootstrap struct{ stopped atomic.Bool }

func (b *SlowBootstrap) Constructor() {}

func (b *SlowBootstrap) Startup(
	context.Context, miruken.Handler,
) *promise.Promise[struct{}] {
	return promise.Empty()
}

func (b *SlowBootstrap) Shutdown(
	ctx context.Context,
) *promise.Promise[struct{}] {
	return promise.New(ctx, func(
		resolve func(struct{}), _ func(error), _ func(func()),
	) {
		time.Sleep(20 * time.Millisecond)
		b.stopped.Store(true)
		resolve(struct{}{})
	})
}

// StuckStartup starts only when the startup deadline has passed.  A short
// delay is not enough: on a busy machine it can finish before the deadline
// is noticed.
type StuckStartup struct{}

func (b *StuckStartup) Constructor() {}

func (b *StuckStartup) Startup(
	ctx context.Context, _ miruken.Handler,
) *promise.Promise[struct{}] {
	return untilDone(ctx)
}

func (b *StuckStartup) Shutdown(
	context.Context,
) *promise.Promise[struct{}] {
	return promise.Empty()
}

// StuckShutdown shuts down only when the shutdown deadline has passed.
type StuckShutdown struct{}

func (b *StuckShutdown) Constructor() {}

func (b *StuckShutdown) Startup(
	context.Context, miruken.Handler,
) *promise.Promise[struct{}] {
	return promise.Empty()
}

func (b *StuckShutdown) Shutdown(
	ctx context.Context,
) *promise.Promise[struct{}] {
	return untilDone(ctx)
}

// untilDone returns a promise that only ends when ctx cancels it.
func untilDone(ctx context.Context) *promise.Promise[struct{}] {
	return promise.New(ctx, func(
		func(struct{}), func(error), func(func()),
	) {
	})
}

type MyInstaller struct {
	count int
}

func (i *MyInstaller) Install(
	b *setup.Builder,
) error {
	if b.Tag(reflect.TypeFor[*MyInstaller]()) {
		i.count++
		b.Specs(&MultiHandler{})
	}
	return nil
}

type RootInstaller struct{}

func (i *RootInstaller) DependsOn() []setup.Feature {
	return []setup.Feature{&MyInstaller{}}
}

func (i *RootInstaller) Install(
	_ *setup.Builder,
) error {
	return nil
}

type BadInstaller struct{}

func (i BadInstaller) Install(
	*setup.Builder,
) error {
	return errors.New("insufficient resources")
}

func (i BadInstaller) AfterInstall(
	*setup.Builder, *mc.Context,
) error {
	return errors.New("process failed to start")
}

type SetupTestSuite struct {
	suite.Suite
}

func (suite *SetupTestSuite) TestSetup() {
	suite.Run("Specs", func() {
		ctx, _ := setup.New(TestFeature).Context()
		defer ctx.End(nil)

		result := ctx.Handle(&Foo{}, false, nil)
		suite.False(result.IsError())
		suite.Equal(miruken.Handled, result)

		result = ctx.Handle(&Baz{}, false, nil)
		suite.False(result.IsError())
		suite.Equal(miruken.NotHandled, result)
	})

	suite.Run("ExcludeSpecs", func() {
		ctx, _ := setup.New(TestFeature).ExcludeSpecs(
			func(spec miruken.HandlerSpec) bool {
				switch ts := spec.(type) {
				case miruken.TypeSpec:
					name := ts.Name()
					return name == "MultiHandler" || strings.Contains(name, "Invalid")
				default:
					return false
				}
			},
			func(spec miruken.HandlerSpec) bool {
				if ts, ok := spec.(miruken.TypeSpec); ok {
					return ts.Type() == reflect.TypeFor[*EverythingHandler]()
				}
				return false
			}).Context()
		defer ctx.End(nil)

		m, _, ok, err := miruken.Resolve[*MultiHandler](ctx)
		suite.False(ok)
		suite.Nil(err)
		suite.Nil(m)

		e, _, ok, err := miruken.Resolve[*EverythingHandler](ctx)
		suite.False(ok)
		suite.Nil(err)
		suite.Nil(e)
	})

	suite.Run("WithoutInference", func() {
		ctx, _ := setup.New(TestFeature).
			WithoutInference().
			Context()
		defer ctx.End(nil)

		result := ctx.Handle(&Foo{}, false, nil)
		suite.False(result.IsError())
		suite.Equal(miruken.NotHandled, result)

		m, _, ok, err := miruken.Resolve[*MultiHandler](ctx)
		suite.False(ok)
		suite.Nil(err)
		suite.Nil(m)
	})

	suite.Run("Installs once", func() {
		installer := &MyInstaller{}
		ctx, err := setup.New(installer, installer).Context()
		defer ctx.End(nil)
		suite.Nil(err)
		suite.Equal(1, installer.count)
		result := ctx.Handle(&Foo{}, false, nil)
		suite.False(result.IsError())
		suite.Equal(miruken.Handled, result)
	})

	suite.Run("Installs Dependencies", func() {
		ctx, err := setup.New(&RootInstaller{}).Context()
		defer ctx.End(nil)
		suite.Nil(err)
		result := ctx.Handle(&Foo{}, false, nil)
		suite.False(result.IsError())
		suite.Equal(miruken.Handled, result)
		multi, _, ok, err := miruken.Resolve[*MultiHandler](ctx)
		suite.True(ok)
		suite.Nil(err)
		suite.NotNil(multi)
	})

	suite.Run("Overrides Dependencies", func() {
		installer := &MyInstaller{10}
		ctx, err := setup.New(&RootInstaller{}, installer).Context()
		defer ctx.End(nil)
		suite.Nil(err)
		suite.NotNil(ctx)
		suite.Equal(11, installer.count)
	})

	suite.Run("Errors", func() {
		installer := BadInstaller{}
		_, err := setup.New(installer).Context()
		suite.Equal("insufficient resources\nprocess failed to start", err.Error())
	})

	suite.Run("Bootstrap", func() {
		suite.Run("Startup Timeout", func() {
			ctx, err := setup.New().
				Specs(&StuckStartup{}).
				Options(setup.Options{StartupTimeout: time.Millisecond}).
				Context()
			suite.Nil(ctx)
			var canceled promise.CanceledError
			suite.ErrorAs(err, &canceled)
			suite.Equal(context.DeadlineExceeded, canceled.Cause())
		})

		suite.Run("Shutdown Timeout", func() {
			var failure error
			ctx, err := setup.New().
				Specs(&StuckShutdown{}).
				Options(setup.Options{
					ShutdownTimeout: time.Millisecond,
					ShutdownFailed:  func(err error) { failure = err },
				}).
				Context()
			suite.Require().NoError(err)
			suite.NotPanics(func() { ctx.End(nil) })
			suite.ErrorIs(failure, context.DeadlineExceeded)
		})

		suite.Run("Shutdown Failure", func() {
			var failure error
			failing := &FailingBootstrap{}
			ctx, err := setup.New().
				Specs(&FailingBootstrap{}, &SlowBootstrap{}).
				Handlers(failing).
				Options(setup.Options{
					ShutdownFailed: func(err error) { failure = err },
				}).
				Context()
			suite.Require().NoError(err)
			slow, _, _, err := miruken.Resolve[*SlowBootstrap](ctx)
			suite.Require().NoError(err)
			suite.NotPanics(func() { ctx.End(nil) })
			suite.ErrorContains(failure, "cannot close")
			suite.True(slow.stopped.Load(), "did not wait for the others")
		})
	})
}

func TestSetupTestSuite(t *testing.T) {
	suite.Run(t, new(SetupTestSuite))
}
