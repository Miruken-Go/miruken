package test

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/creates"
	"github.com/miruken-go/miruken/v2/security"
	"github.com/miruken-go/miruken/v2/security/login"
	"github.com/miruken-go/miruken/v2/security/principal"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/require"
)

var reuseLogins atomic.Int32

type reuseModule struct{}

func (m *reuseModule) Constructor(_ *struct {
	creates.It `key:"reuse"`
}) {
}
func (m *reuseModule) Login(s security.MutableSubject, _ miruken.Handler) error {
	reuseLogins.Add(1)
	s.AddPrincipals(principal.Role("r"))
	return nil
}
func (m *reuseModule) Logout(s security.MutableSubject, _ miruken.Handler) error {
	s.RemovePrincipals(principal.Role("r"))
	return nil
}

func TestLoginContextCanBeReused(t *testing.T) {
	handler, err := setup.New().Specs(&reuseModule{}).Context()
	require.NoError(t, err)

	t.Run("after logout", func(t *testing.T) {
		reuseLogins.Store(0)
		ctx, err := login.NewFlow(login.Flow{{Module: "reuse"}})
		require.NoError(t, err)
		for range 2 {
			subject, err := ctx.Login(handler).Await()
			require.NoError(t, err)
			require.True(t, subject.Authenticated())
			_, err = ctx.Logout(handler).Await()
			require.NoError(t, err)
		}
		require.EqualValues(t, 2, reuseLogins.Load())
		_, err = ctx.Logout(handler).Await()
		require.Error(t, err, "nothing is logged in")
	})

	t.Run("concurrently", func(t *testing.T) {
		reuseLogins.Store(0)
		ctx, err := login.NewFlow(login.Flow{{Module: "reuse"}})
		require.NoError(t, err)
		var wait sync.WaitGroup
		for range 8 {
			wait.Go(func() {
				_, err := ctx.Login(handler).Await()
				require.NoError(t, err)
			})
		}
		wait.Wait()
		require.EqualValues(t, 1, reuseLogins.Load(), "one login is shared")
	})
}
