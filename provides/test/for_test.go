package test

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/suite"
)

type (
	Worker interface {
		Work() string
	}

	APIClient struct {
		Name string
	}

	APIClientRetry struct {
		*APIClient
	}

	APIService struct {
		client *APIClient
	}

	APIService1 struct {
		client *APIClient
	}

	APIService2 struct {
		client *APIClient
	}

	APIService3 struct {
		client *APIClientRetry
	}

	APICluster struct {
		workers []Worker
	}

	APIProvider struct {
		def     APIClient
		client1 APIClient
		client2 APIClient
		client3 APIClient
	}
)

// ApiClientRetry

func (s *APIClientRetry) Constructor(
	client *APIClient,
) {
	s.APIClient = client
}

// ApiService

func (s *APIService) Constructor(
	client *APIClient,
) {
	s.client = client
}

func (s *APIService) Work() string {
	return s.client.Name + " for ApiService"
}

// ApiService1

func (s *APIService1) Constructor(client *APIClient) {
	s.client = client
}

func (s *APIService1) Work() string {
	return s.client.Name + " for ApiService1"
}

// ApiService2

func (s *APIService2) Constructor(client *APIClient) {
	s.client = client
}

func (s *APIService2) Work() string {
	return s.client.Name + " for ApiService2"
}

// ApiService3

func (s *APIService3) Work() string {
	return s.client.Name + " for ApiService3"
}

// ApiCluster

func (c *APICluster) Constructor(workers []Worker) {
	c.workers = workers
}

func (c *APICluster) Work() string {
	if len(c.workers) == 0 {
		return ""
	}
	next := rand.Intn(len(c.workers))
	return "Cluster: " + c.workers[next].Work()
}

// ApiProvider

func (p *APIProvider) Constructor() {
	p.def = APIClient{"default"}
	p.client1 = APIClient{"Client1"}
	p.client2 = APIClient{"Client2"}
	p.client3 = APIClient{"Client3"}
}

func (p *APIProvider) ClientForService1(
	_ *struct {
		provides.It
		provides.For[APIService1]
	},
) *APIClient {
	return &p.client1
}

func (p *APIProvider) ClientForService2(
	_ *struct {
		provides.It
		provides.For[APIService2]
	},
) *APIClient {
	return &p.client2
}

func (p *APIProvider) ClientForService3(
	_ *struct {
		provides.It
		provides.ForGraph[APIService3]
	},
) *APIClient {
	return &p.client3
}

// Methods in GO are sorted in lexicographic order and registered
// in that order, so we prefix with Z to ensure it is last.
func (p *APIProvider) ZDefaultClient(
	_ *provides.It,
) *APIClient {
	return &p.def
}

func (p *APIProvider) APIService3(
	_ *provides.It, client *APIClientRetry,
) *APIService3 {
	return &APIService3{client: client}
}

type ForTestSuite struct {
	suite.Suite
	specs []any
}

func (suite *ForTestSuite) SetupTest() {
	suite.specs = []any{
		&APIClientRetry{},
		&APIService{},
		&APIService1{},
		&APIService2{},
		&APICluster{},
		&APIProvider{},
	}
}

func (suite *ForTestSuite) Setup(specs ...any) (*context.Context, error) {
	if len(specs) == 0 {
		specs = suite.specs
	}
	return setup.New().Specs(specs...).Context()
}

func (suite *ForTestSuite) TestFor() {
	suite.Run("Default", func() {
		handler, _ := suite.Setup()
		svc1, _, ok, err := miruken.Resolve[*APIService](handler)
		suite.True(ok)
		suite.Nil(err)
		suite.NotNil(svc1)
		suite.Equal("default for ApiService", svc1.Work())
	})

	suite.Run("Constructor", func() {
		handler, _ := suite.Setup()
		svc1, _, ok, err := miruken.Resolve[*APIService1](handler)
		suite.True(ok)
		suite.Nil(err)
		suite.NotNil(svc1)
		suite.Equal("Client1 for ApiService1", svc1.Work())

		svc2, _, ok, err := miruken.Resolve[*APIService2](handler)
		suite.True(ok)
		suite.Nil(err)
		suite.NotNil(svc2)
		suite.Equal("Client2 for ApiService2", svc2.Work())
	})

	suite.Run("Method", func() {
		handler, _ := suite.Setup()
		svc3, _, ok, err := miruken.Resolve[*APIService3](handler)
		suite.True(ok)
		suite.Nil(err)
		suite.NotNil(svc3)
		suite.Equal("Client3 for ApiService3", svc3.Work())
	})

	suite.Run("Interface", func() {
		handler, _ := suite.Setup(&APIService2{}, &APIProvider{})
		wkr, _, ok, err := miruken.Resolve[Worker](handler)
		suite.True(ok)
		suite.Nil(err)
		suite.NotNil(wkr)
		suite.Equal("Client2 for ApiService2", wkr.Work())
	})

	suite.Run("Hierarchy", func() {
		handler, _ := suite.Setup()
		cluster, _, ok, err := miruken.Resolve[*APICluster](handler)
		suite.True(ok)
		suite.Nil(err)
		suite.NotNil(cluster)
		work := cluster.Work()
		suite.True(strings.HasPrefix(work, "Cluster: "))
		if strings.HasSuffix(work, "ApiService") {
			suite.Equal("Cluster: default for ApiService", work)
		} else if strings.Contains(work, "ApiService1") {
			suite.Equal("Cluster: Client1 for ApiService1", work)
		} else if strings.Contains(work, "ApiService2") {
			suite.Equal("Cluster: Client2 for ApiService2", work)
		} else if strings.Contains(work, "ApiService3") {
			suite.Equal("Cluster: Client3 for ApiService3", work)
		}
	})
}

func TestForTestSuite(t *testing.T) {
	suite.Run(t, new(ForTestSuite))
}
