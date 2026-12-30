// Package miruken dispatches callbacks to handlers, and builds dependency
// injection, command handling, validation and security on that one mechanism.
//
// A handler is an ordinary type.  Its methods say what they handle with a first
// parameter which embeds a marker, such as handles.It for a command or
// provides.It for a dependency.  Handlers are found by the type of the callback,
// using variance, and their other parameters are resolved for them.
//
//	type Orders struct{}
//
//	func (o *Orders) Place(_ *handles.It, order PlaceOrder) (OrderPlaced, error)
//
// The setup package registers handlers and returns the context.Context, a
// Handler, which calls are made against.
//
//	root, err := setup.New(api.Feature()).Specs(&Orders{}).Context()
//
// Filters run around handler methods, in stages, for concerns such as logging,
// authorization and validation.  Features bundle handlers and filters.
package miruken
