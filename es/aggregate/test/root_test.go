package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/es"
	"github.com/miruken-go/miruken/v2/es/aggregate"
	"github.com/miruken-go/miruken/v2/es/test/todo"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/suite"
)

type RootTestSuite struct {
	suite.Suite
	specs []any
}

func (suite *RootTestSuite) SetupTest() {
	suite.specs = []any{
		&todo.List{},
	}
}

func (suite *RootTestSuite) Setup(specs ...any) (*context.Context, error) {
	if len(specs) == 0 {
		specs = suite.specs
	}
	return setup.New(es.Feature()).
		Specs(specs...).
		Context()
}

func (suite *RootTestSuite) TestRoot() {
	suite.Run("Resolve", func() {
		suite.Run("Latest", func() {
			ctx, _ := suite.Setup()
			list1, _, ok, err := provides.Type[*todo.List](ctx)
			suite.True(ok)
			suite.Nil(err)
			suite.NotNil(list1)
		})

		suite.Run("Version", func() {
			ctx, _ := suite.Setup()
			handler := miruken.BuildUp(ctx, aggregate.Version(2))
			list1, _, ok, err := provides.Type[*todo.List](handler)
			suite.True(ok)
			suite.Nil(err)
			suite.NotNil(list1)
		})
	})
}

func TestRootTestSuite(t *testing.T) {
	suite.Run(t, new(RootTestSuite))
}
