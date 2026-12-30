// Package httpsrv serves handlers over HTTP.
//
// API returns an http.Handler which decodes a posted message, sends or publishes
// it, and encodes the result.  Use and Handler adapt other endpoints, and
// Middleware wraps them.
package httpsrv
