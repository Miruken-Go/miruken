// Package api sends messages to handlers, in process or remotely, without the
// caller knowing which.
//
// Send expects a response, Post expects none, and Publish reaches every handler.
// Wrapping a message with RouteTo directs it to another address, which a
// registered route, such as that of api/http, delivers.  Batches, scheduling,
// multipart content and a Stash of transient data build on the same messages.
package api
