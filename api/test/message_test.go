package test

import (
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/either"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/suite"
)

type (
	Launch struct {
		Missile string
	}

	MissileTracked struct {
		LaunchCode string
		Count      int
	}

	// Detonate is handled by panicking with an error value.
	Detonate struct{}

	MissionControlHandler struct{}

	PresidentHandler struct{}
)

func (m *MissionControlHandler) Launch(
	_ *handles.It, launch Launch,
) *promise.Promise[string] {
	if missile := launch.Missile; missile == "Tomahawk" {
		panic(fmt.Sprintf("launch misfire: %v", missile))
	}
	launchCode := m.launchCode()
	return promise.Resolve(launchCode)
}

var errKaboom = errors.New("kaboom")

func (m *MissionControlHandler) Detonate(
	_ *handles.It, _ Detonate,
) {
	panic(errKaboom)
}

func (m *MissionControlHandler) Track(
	_ *handles.It, track *MissileTracked,
) *promise.Promise[struct{}] {
	track.Count++
	if track.Count == 2 {
		return promise.Empty()
	}
	return nil
}

func (p *PresidentHandler) Track(
	_ *handles.It, track *MissileTracked,
) *promise.Promise[struct{}] {
	track.Count++
	if track.Count == 2 {
		return promise.Empty()
	}
	return nil
}

func (m *MissionControlHandler) launchCode() string {
	return strconv.FormatInt(time.Now().UnixNano(), 10)
}

type MessageTestSuite struct {
	suite.Suite
}

func (suite *MessageTestSuite) Setup() *context.Context {
	ctx, _ := setup.New(
		TestFeature,
		api.Feature(),
	).Context()
	return ctx
}

func (suite *MessageTestSuite) TestMessage() {
	suite.Run("Success", func() {
		red := api.Success("red")
		blue := api.Success("blue")
		result := either.FlatMap(red, func(r1 string) either.Monad[error, string] {
			return either.FlatMap(blue, func(r2 string) either.Monad[error, string] {
				return api.Success(fmt.Sprintf("%v %v", r1, r2))
			})
		})
		either.Match(result,
			func(error) { suite.Fail("unexpected") },
			func(s string) { suite.Equal("red blue", s) })
	})

	suite.Run("Failure", func() {
		red := api.Success("red")
		blue := api.Success("blue")
		result := either.FlatMap(red, func(_ string) either.Monad[error, string] {
			return either.FlatMap(blue, func(_ string) either.Monad[error, string] {
				return api.Failure[string](errors.New("broken"))
			})
		})
		either.Match(result,
			func(err error) { suite.Equal("broken", err.Error()) },
			func(string) { suite.Fail("unexpected") })
	})

	suite.Run("Post", func() {
		handler := suite.Setup()
		p, err := api.Post(handler, Launch{Missile: "Patriot"})
		suite.Nil(err)
		suite.NotNil(p)
		_, err = p.Await()
		suite.Nil(err)
	})

	suite.Run("Send", func() {
		handler := suite.Setup()
		launch := Launch{Missile: "Patriot"}
		_, pc, err := api.Send[string](handler, launch)
		suite.Nil(err)
		suite.NotNil(pc)
		code, err := pc.Await()
		suite.Nil(err)
		suite.NotEmpty(code)
	})

	suite.Run("Send Panic", func() {
		handler := suite.Setup()
		launch := Launch{Missile: "Tomahawk"}
		_, _, err := api.Send[string](handler, launch)
		suite.NotNil(err)
		suite.Equal("send: panic: launch misfire: Tomahawk", err.Error())
	})

	suite.Run("Post Panic", func() {
		handler := suite.Setup()
		_, err := api.Post(handler, Launch{Missile: "Tomahawk"})
		suite.EqualError(err, "post: panic: launch misfire: Tomahawk")
	})

	suite.Run("Publish Panic", func() {
		handler := suite.Setup()
		_, err := api.Publish(handler, Launch{Missile: "Tomahawk"})
		suite.EqualError(err, "publish: panic: launch misfire: Tomahawk")
	})

	suite.Run("Panic With Error", func() {
		// a panic that is already an error is returned unchanged
		handler := suite.Setup()
		_, err := api.Post(handler, Detonate{})
		suite.Same(errKaboom, err)
		_, _, err = api.Send[string](handler, Detonate{})
		suite.Same(errKaboom, err)
		_, err = api.Publish(handler, Detonate{})
		suite.Same(errKaboom, err)
	})

	suite.Run("Invalid Arguments", func() {
		handler := suite.Setup()
		msg := Launch{Missile: "Patriot"}
		suite.PanicsWithValue("handler cannot be nil", func() { _, _ = api.Post(nil, msg) })
		suite.PanicsWithValue("message cannot be nil", func() { _, _ = api.Post(handler, nil) })
		suite.PanicsWithValue("handler cannot be nil", func() { _, _, _ = api.Send[string](nil, msg) })
		suite.PanicsWithValue("request cannot be nil", func() { _, _, _ = api.Send[string](handler, nil) })
		suite.PanicsWithValue("handler cannot be nil", func() { _, _ = api.Publish(nil, msg) })
		suite.PanicsWithValue("message cannot be nil", func() { _, _ = api.Publish(handler, nil) })
	})

	suite.Run("Publish", func() {
		handler := suite.Setup()
		launch := Launch{Missile: "Patriot"}
		_, pc, err := api.Send[string](handler, launch)
		suite.Nil(err)
		code, err := pc.Await()
		suite.Nil(err)
		tracked := &MissileTracked{LaunchCode: code}
		pt, err := api.Publish(handler, tracked)
		suite.Nil(err)
		suite.NotNil(pt)
		_, err = pt.Await()
		suite.Equal(2, tracked.Count)
	})
}

func TestMessageTestSuite(t *testing.T) {
	suite.Run(t, new(MessageTestSuite))
}
