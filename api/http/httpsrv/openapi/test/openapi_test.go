package test

import (
	"fmt"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/miruken-go/miruken/api/http/httpsrv/openapi/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/http"
	"github.com/miruken-go/miruken/v2/api/http/httpsrv"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/suite"
)

//go:generate $GOPATH/bin/miruken -tests

type (
	Address struct {
		Line  string
		City  string
		State string
		Zip   string
	}

	PlayerData struct {
		ID        int32
		Name      string
		BirthDate time.Time
		Address   Address
		Version   int32
	}

	CreatePlayer struct {
		Name      string
		BirthDate time.Time
		Address   Address
	}

	UpdatePlayer struct {
		ID        int32
		Name      string
		BirthDate time.Time
		Address   Address
	}

	PlayerResult struct {
		ID      int32
		Version int32
	}

	PlayerHandler struct {
		nextID int32
		store  map[int32]*PlayerData
	}
)

func (p *PlayerHandler) Constructor() {
	p.store = make(map[int32]*PlayerData)
}

func (p *PlayerHandler) CreatePlayer(
	_ *handles.It, create CreatePlayer,
) *promise.Promise[PlayerResult] {
	id := atomic.AddInt32(&p.nextID, 1)
	player := PlayerData{
		ID:        id,
		Name:      create.Name,
		BirthDate: create.BirthDate,
		Address:   create.Address,
		Version:   1,
	}
	p.store[id] = &player
	return promise.Resolve(PlayerResult{id, player.Version})
}

func (p *PlayerHandler) UpdatePlayer(
	_ *handles.It, update UpdatePlayer,
) *promise.Promise[PlayerResult] {
	if player, ok := p.store[update.ID]; !ok {
		nf := fmt.Errorf("player with id %v not found", update.ID)
		return promise.Reject[PlayerResult](nf)
	} else {
		player.Version++
		return promise.Resolve(PlayerResult{player.ID, player.Version})
	}
}

type OpenAPITestSuite struct {
	suite.Suite
	openapi *openapi.Installer
	ctx     *context.Context
	srv     *httptest.Server
}

func (suite *OpenAPITestSuite) Setup(specs ...any) *context.Context {
	ctx, _ := setup.New(
		TestFeature, http.Feature(), stdjson.Feature()).
		Specs(&api.GoPolymorphism{}).
		Specs(specs...).
		Context()
	return ctx
}

func (suite *OpenAPITestSuite) SetupTest() {
	suite.openapi = openapi.Feature(&openapi3.T{
		Info: &openapi3.Info{
			Title:       "Team Api",
			Description: "REST Api used for managing Teams",
			License: &openapi3.License{
				Name: "MIT",
				URL:  "https://opensource.org/licenses/MIT",
			},
			Contact: &openapi3.Contact{
				URL: "https://github.com/craig/team-microservice",
			},
		},
		Servers: openapi3.Servers{
			&openapi3.Server{
				Description: "Local development",
				URL:         "http://127.0.0.1:9234",
			},
		},
	})
	ctx, _ := setup.New(
		TestFeature, stdjson.Feature(), suite.openapi).
		Specs(&api.GoPolymorphism{}).
		Context()
	suite.ctx = ctx
	suite.srv = httptest.NewServer(httpsrv.API(suite.ctx))
}

func (suite *OpenAPITestSuite) TearDownTest() {
	suite.srv.CloseClientConnections()
	suite.srv.Close()
	suite.ctx.End(nil)
}

func (suite *OpenAPITestSuite) TestOpenApi() {
	suite.Run("Generates OpenApi", func() {
		docs := suite.openapi.Docs()
		// The framework's types, and those of this test as the application.
		suite.Len(docs, 2)
		suite.Contains(docs, "github.com/miruken-go/miruken/v2")
		suite.Contains(docs, "anonymous")
	})
}

func TestOpenApiTestSuite(t *testing.T) {
	suite.Run(t, new(OpenAPITestSuite))
}
