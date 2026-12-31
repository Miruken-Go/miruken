package login

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/config"
	"github.com/miruken-go/miruken/v2/creates"
	"github.com/miruken-go/miruken/v2/internal"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/security"
)

type (
	// Context coordinates the entire login process.
	Context struct {
		lock      sync.Mutex // one login or logout at a time
		flow      Flow
		flowAlias string
		modules   []Module
		subject   security.MutableSubject
	}

	// Error reports a failure during the login process.
	Error struct {
		Cause error
	}
)

// Error

func (e Error) Error() string {
	if internal.IsNil(e.Cause) {
		return "login failed"
	}
	return "login failed: " + e.Cause.Error()
}

func (e Error) Unwrap() error {
	return e.Cause
}

// Context

// Login performs the authentication.
// returns the authenticated security.Subject or
// and error if authentication failed.
func (c *Context) Login(
	handler miruken.Handler,
) *promise.Promise[security.Subject] {
	if internal.IsNil(handler) {
		panic("handler cannot be nil")
	}

	return promise.New(context.Background(), func(resolve func(security.Subject), reject func(error), _ func(func())) {
		c.lock.Lock()
		defer c.lock.Unlock()

		// Already authenticated?
		if !internal.IsNil(c.subject) {
			resolve(security.Snapshot(c.subject))
			return
		}

		// Initialize flow modules
		if err := c.initFlow(handler); err != nil {
			reject(Error{err})
			return
		}

		subject := security.NewSubject()
		for i, mod := range c.modules {
			err := mod.Login(subject, handler)
			if err != nil {
				for ii := i - 1; ii >= 0; ii-- {
					// Remove principals from successful modules
					_ = c.modules[ii].Logout(subject, handler)
				}
				reject(Error{err})
				return
			}
		}
		c.subject = subject
		resolve(security.Snapshot(subject))
	})
}

// Logout the security.Subject.  A later Login authenticates again.
func (c *Context) Logout(
	handler miruken.Handler,
) *promise.Promise[security.Subject] {
	return promise.New(context.Background(), func(resolve func(security.Subject), reject func(error), _ func(func())) {
		c.lock.Lock()
		defer c.lock.Unlock()

		subject := c.subject
		if internal.IsNil(subject) {
			reject(Error{errors.New("login must succeed first")})
			return
		}
		for _, mod := range c.modules {
			err := mod.Logout(subject, handler)
			if err != nil {
				reject(Error{err})
				return
			}
		}
		c.subject = nil
		resolve(security.Snapshot(subject))
	})
}

func (c *Context) initFlow(
	handler miruken.Handler,
) error {
	if c.modules != nil {
		return nil
	}
	if flowAlias := c.flowAlias; flowAlias != "" {
		f, _, ok, err := provides.Type[Flow](handler, &config.Load{Path: flowAlias})
		if err != nil {
			return err
		} else if !ok {
			return fmt.Errorf("unable to load flow %q", flowAlias)
		}
		c.flow = f
	}
	modules := make([]Module, len(c.flow))
	for i, entry := range c.flow {
		opts := entry.Options
		if opts == nil {
			opts = map[string]any{}
		}
		h := miruken.BuildUp(handler, miruken.With(opts))
		m, mp, err := creates.Key[Module](h, entry.Module)
		if err != nil {
			return err
		} else if mp != nil {
			if m, err = mp.Await(); err != nil {
				return err
			}
		}
		modules[i] = m
	}

	c.modules = modules
	return nil
}

// New creates a Context from the configured flow reference.
// `flow` is used as the path into the application configuration.
func New(flow string) *Context {
	if flow == "" {
		panic("login: flow cannot be empty")
	}
	return &Context{flowAlias: flow}
}

// NewFlow creates a Context from the supplied flow entries.
func NewFlow(flow Flow) (*Context, error) {
	if err := flow.Validate(); err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	return &Context{flow: flow}, nil
}
