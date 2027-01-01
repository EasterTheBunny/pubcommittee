// Package writeapi is the credentialed HTTP service of PubCommittee: sign-in
// with a provider, server-side sessions, and the write barriers every write
// passes. It is the only service the browser sends credentials to
// (architecture § Identity and personal data).
//
// This package owns the service, authentication, and barriers. Later tasks
// add their routes through Server.HandleWrite and Server.HandleSession, so a
// new write route cannot skip a barrier:
//
//	bearer token refused -> Origin -> session -> account state -> rate limit -> anti-forgery token
//
// Nothing here stores or logs a provider subject, an IP address, a cookie
// value, or a request body.
package writeapi
