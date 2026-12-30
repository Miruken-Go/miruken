package miruken_test

import (
	"fmt"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
)

type (
	Greet struct{ Name string }

	Greeting struct{ Text string }

	Style struct{ Prefix string }

	Greeter struct{}

	Styles struct{}

	Listener struct{}

	AuditListener struct{}
)

// Greet handles the Greet command.  Its Style is resolved for it.
func (g *Greeter) Greet(
	_ *handles.It, greet Greet, style *Style,
) Greeting {
	return Greeting{style.Prefix + " " + greet.Name}
}

// Style provides the Style dependency.
func (s *Styles) Style(_ *provides.It) *Style {
	return &Style{Prefix: "Hello"}
}

func (l *Listener) Greeted(_ *handles.It, greeted *Greeting) {
	fmt.Println("heard", greeted.Text)
}

func (l *AuditListener) Greeted(_ *handles.It, greeted *Greeting) {
	fmt.Println("recorded", greeted.Text)
}

// A handler says what it handles, and asks for what it needs.
func Example() {
	root, err := setup.New().Specs(&Greeter{}, &Styles{}).Context()
	if err != nil {
		fmt.Println(err)
		return
	}
	defer root.Dispose()

	greeting, _, err := miruken.Execute[Greeting](root, Greet{"Ada"})
	fmt.Println(greeting.Text, err)
	// Output: Hello Ada <nil>
}

// CommandAll reaches every handler of a command.
func ExampleCommandAll() {
	root, err := setup.New().Specs(&Listener{}, &AuditListener{}).Context()
	if err != nil {
		fmt.Println(err)
		return
	}
	defer root.Dispose()

	_, err = miruken.CommandAll(root, &Greeting{"Hi"})
	fmt.Println(err)
	// Unordered output:
	// heard Hi
	// recorded Hi
	// <nil>
}

// Dependencies can be resolved directly.
func ExampleResolve() {
	root, err := setup.New().Specs(&Styles{}).Context()
	if err != nil {
		fmt.Println(err)
		return
	}
	defer root.Dispose()

	style, _, ok, err := miruken.Resolve[*Style](root)
	fmt.Println(style.Prefix, ok, err)
	// Output: Hello true <nil>
}
