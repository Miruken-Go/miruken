// Package other depends on a type of the fixture package.
package other

import (
	"github.com/miruken-go/miruken/v2/handles"

	"fixture"
)

type ConsumerHandler struct{}

func (*ConsumerHandler) Hello(
	_ *handles.It, _ fixture.Hello, _ *fixture.Cache,
) {
}
