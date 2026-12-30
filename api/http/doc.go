// Package http routes api messages to a remote server over HTTP.
//
// A message wrapped with api.RouteTo and an http or https address is encoded,
// posted, and its response decoded.  Policy values add behavior such as
// authentication to the request.
package http
