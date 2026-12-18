// Package apitoken makes and checks the token with which a caller tells an
// API of a bounded context who calls (TPL-0030): a JWT signed with ES256
// (ECDSA on P-256 with SHA-256) that lives one minute.
//
// The server of Next.js signs one for each call, as the issuer "web", for the
// person of the session. A context that calls the API of another context
// signs one of its own, as the issuer that is its name, for its process. The
// API verifies the token against the public keys of its callers alone, the
// issuers that its API document names in x-callers (Trust, TPL-0033), and
// platform/httpserver hands the verified Caller to the operations through the
// context of the request.
//
// The claims of a token:
//
//	iss    the issuer: web, or the name of the calling context
//	aud    the name of the context that is called, one value
//	sub    the id of the person, or the name of the calling context
//	iat    when the token was signed
//	exp    when it ends, one minute after iat
//	email  the email address of a person; a token of a process has none
//	roles  the roles of a person, a list of strings, empty for most people;
//	       a token of a process has none
//
// Whether an issuer speaks for people or is the process of a context follows
// from its name (KindOf): web speaks for people, and a context calls as its
// process. A token cannot choose.
package apitoken

import (
	"context"
	"regexp"
	"time"
)

// Lifetime is how long a token that a service signs for a call lives.
const Lifetime = time.Minute

// Leeway is how far the clocks of the signer and of the API may differ: an
// API accepts a token whose iat lies up to this far in the future, and one
// whose exp passed less than this long ago.
const Leeway = 30 * time.Second

// Web is the issuer of the tokens that the server of Next.js signs for the
// person of a session.
const Web = "web"

// algorithm is the one algorithm of a token. The verifier takes it from this
// code, never from the header of a token.
const algorithm = "ES256"

// issuerName is the form of the name of an issuer: web, or the name of a
// context. The name also forms the name of a variable of the environment.
var issuerName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// CallerKind says whether a caller is a person or the process of a context.
type CallerKind string

// The kinds of caller.
const (
	// Person is a person, in whose name an issuer that speaks for people,
	// such as web, signed the token.
	Person CallerKind = "person"
	// Process is the process of a context, which signed the token itself.
	Process CallerKind = "process"
)

// Caller is who sends a request, as its verified token says.
type Caller struct {
	// Kind is a person, or the process of a context.
	Kind CallerKind
	// ID is the id of the person (the claim sub), or the name of the
	// context whose process calls.
	ID string
	// Email is the email address of a person (the claim email), never
	// empty. A process has none: an address in its token means nothing. It
	// is personal data: no log names it.
	Email string
	// Roles are the roles of a person, none for most people. A process has
	// none: roles in its token mean nothing.
	Roles []string
}

type callerKey struct{}

// WithCaller returns a copy of ctx that carries the verified caller of a
// request. platform/httpserver calls it, after it verified the token.
func WithCaller(ctx context.Context, caller Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, caller)
}

// CallerFrom returns the verified caller of the request whose context ctx
// is, and false for an operation that the API document marks as open
// (security: []). Only the operations of an adapter http read it: a use case
// and the domain never read who acts from a context (TPL-0030).
func CallerFrom(ctx context.Context) (Caller, bool) {
	caller, ok := ctx.Value(callerKey{}).(Caller)
	return caller, ok
}
