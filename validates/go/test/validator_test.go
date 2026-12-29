package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/miruken-go/miruken/v2/validates"
	govalidator "github.com/miruken-go/miruken/validates/go/v2"
	"github.com/stretchr/testify/suite"
)

//go:generate $GOPATH/bin/miruken -tests

// Address contains user address information.
type Address struct {
	Street string `valid:"required"`
	Zip    string `valid:"numeric,required"`
}

// User contains user information.
type User struct {
	ID       int
	Name     string `valid:"required"`
	Email    string `valid:"required,email"`
	Password string `valid:"required"`
	Age      int    `valid:"required"`
	Home     *Address
	Work     []Address `valid:"required"`
}

// Command to create a User.
type CreateUser struct {
	User User
}

// UserHandler handles User commands.
type UserHandler struct {
	userID int
}

func (u *UserHandler) CreateUser(
	_ *handles.It, create *CreateUser,
) User {
	user := create.User
	u.userID++
	user.ID = u.userID
	return user
}

type ValidatorTestSuite struct {
	suite.Suite
	handler miruken.Handler
}

func (suite *ValidatorTestSuite) SetupTest() {
	suite.handler, _ = setup.New(
		TestFeature,
		govalidator.Feature()).
		Context()
}

func (suite *ValidatorTestSuite) TestValidator() {
	suite.Run("Valid ForSource", func() {
		create := CreateUser{
			User{
				Name:     "John",
				Email:    "john@yahoo.com",
				Password: "123G#678",
				Age:      20,
				Home: &Address{
					Street: "Street",
					Zip:    "123456",
				},
				Work: []Address{{
					Street: "Street",
					Zip:    "123456",
				}, {
					Street: "Street",
					Zip:    "123456",
				}},
			},
		}
		if user, _, err := handles.Request[User](suite.handler, &create); err == nil {
			suite.Equal(1, user.ID)
		} else {
			suite.Fail("unexpected error", err.Error())
		}
	})

	suite.Run("Invalid ForSource", func() {
		create := CreateUser{
			User{
				Email: "john",
				Home:  &Address{},
				Work:  []Address{{}},
			},
		}
		if _, _, err := handles.Request[User](suite.handler, &create); err != nil {
			var outcome *validates.Outcome
			suite.ErrorAs(err, &outcome)
			suite.False(outcome.Valid())
			user := outcome.Path("User")
			suite.Equal("Age: User.Age: non zero value required; Email: User.Email: john does not validate as email; Home: (Street: User.Home.Street: non zero value required; Zip: User.Home.Zip: non zero value required); Name: User.Name: non zero value required; Password: User.Password: non zero value required; Work: (0: (Street: User.Work.0.Street: non zero value required; Zip: User.Work.0.Zip: non zero value required))", user.Error())
		} else {
			suite.Fail("expected error")
		}
	})
}

func TestValidateTestSuite(t *testing.T) {
	suite.Run(t, new(ValidatorTestSuite))
}
