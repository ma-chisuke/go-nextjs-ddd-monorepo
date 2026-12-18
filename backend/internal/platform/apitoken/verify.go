package apitoken

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"errors"
	"fmt"

	"github.com/golang-jwt/jwt/v5"
)

// IssuerKind says what the tokens of an issuer stand for. The configuration
// of the API that verifies them says it, never a token.
type IssuerKind string

// The kinds of issuer.
const (
	// PeopleIssuer speaks for people, as web does: sub is the id of a person,
	// email the email address of that person, and roles the roles.
	PeopleIssuer IssuerKind = "people"
	// ProcessIssuer is a context that calls the API itself: its tokens stand
	// for its process, sub is its name, and they give nobody an address or a
	// role.
	ProcessIssuer IssuerKind = "process"
)

// Issuer is an issuer whose tokens an API accepts.
type Issuer struct {
	// Name is the claim iss of its tokens: web, or the name of a context.
	Name string
	// Kind says what its tokens stand for.
	Kind IssuerKind
	// Keys are its public keys, one or two: a token signed by either is
	// accepted, so that a key can be replaced without a gap.
	Keys []*ecdsa.PublicKey
}

// Verifier checks the tokens that the callers of one API send.
type Verifier struct {
	issuers map[string]Issuer
	parser  *jwt.Parser
}

// NewVerifier returns the verifier of the API of the context audience, which
// accepts the tokens of the issuers. It fails without an issuer, so that no
// API starts open.
func NewVerifier(audience string, issuers ...Issuer) (*Verifier, error) {
	if !issuerName.MatchString(audience) {
		return nil, fmt.Errorf("apitoken: the audience %q is not the name of a context", audience)
	}
	if len(issuers) == 0 {
		return nil, errors.New("apitoken: no issuer, so the API would accept no token")
	}
	byName := make(map[string]Issuer, len(issuers))
	for _, issuer := range issuers {
		if err := issuer.check(); err != nil {
			return nil, fmt.Errorf("apitoken: %w", err)
		}
		if _, ok := byName[issuer.Name]; ok {
			return nil, fmt.Errorf("apitoken: the issuer %s is named twice", issuer.Name)
		}
		byName[issuer.Name] = issuer
	}
	return &Verifier{
		issuers: byName,
		parser: jwt.NewParser(
			jwt.WithValidMethods([]string{algorithm}),
			jwt.WithAudience(audience),
			jwt.WithExpirationRequired(),
			jwt.WithIssuedAt(),
			jwt.WithLeeway(Leeway),
		),
	}, nil
}

func (i Issuer) check() error {
	if !issuerName.MatchString(i.Name) {
		return fmt.Errorf("the issuer %q is not web or the name of a context", i.Name)
	}
	if i.Kind != PeopleIssuer && i.Kind != ProcessIssuer {
		return fmt.Errorf("the issuer %s has the kind %q, not %s or %s", i.Name, i.Kind, PeopleIssuer, ProcessIssuer)
	}
	if len(i.Keys) == 0 || len(i.Keys) > mostKeys {
		return fmt.Errorf("the issuer %s has %d keys, where one or two are needed", i.Name, len(i.Keys))
	}
	for _, key := range i.Keys {
		if key == nil || key.Curve != elliptic.P256() {
			return fmt.Errorf("a key of the issuer %s is not an ECDSA key of P-256", i.Name)
		}
	}
	return nil
}

// claims are the claims that a verified token must have.
type claims struct {
	jwt.RegisteredClaims
	Email string   `json:"email"`
	Roles []string `json:"roles"`
}

// Validate checks what the parser does not: one audience, and a subject.
// The parser calls it after the signature and the times.
func (c claims) Validate() error {
	if len(c.Audience) != 1 {
		return fmt.Errorf("the token names %d audiences, not one", len(c.Audience))
	}
	if c.Subject == "" {
		return errors.New("the token names no subject")
	}
	return nil
}

// Verify returns the caller that the token names, or an error that says why
// the token is not valid. The error never holds the token: it is for the
// log, and the caller of the API gets no reason.
//
// A token is valid when ES256 signed it, the algorithm that this code fixes,
// with a key of an issuer that the verifier knows; when its audience is the
// one of the verifier, and no other; when exp is there and has not passed,
// and iat, if there, does not lie ahead (both with Leeway); and when it names
// a subject. A token of a person names the email address of the person, and
// a token of a process its own context as its subject. No error holds the
// address either: it is personal data, and the log outlives the request.
func (v *Verifier) Verify(token string) (Caller, error) {
	var c claims
	if _, err := v.parser.ParseWithClaims(token, &c, v.keys); err != nil {
		return Caller{}, err
	}
	issuer := v.issuers[c.Issuer]
	switch issuer.Kind {
	case PeopleIssuer:
		if c.Email == "" {
			return Caller{}, errors.New("the token of a person names no email address")
		}
		roles := make([]string, 0, len(c.Roles))
		return Caller{Kind: Person, ID: c.Subject, Email: c.Email, Roles: append(roles, c.Roles...)}, nil
	case ProcessIssuer:
		if c.Subject != issuer.Name {
			return Caller{}, fmt.Errorf("the token of the process %s names another subject", issuer.Name)
		}
		return Caller{Kind: Process, ID: issuer.Name, Roles: []string{}}, nil
	}
	return Caller{}, fmt.Errorf("the issuer %s has no kind", issuer.Name)
}

// keys returns the public keys of the issuer of the token, which the parser
// tries one after the other.
func (v *Verifier) keys(token *jwt.Token) (any, error) {
	name, err := token.Claims.GetIssuer()
	if err != nil {
		return nil, err
	}
	issuer, ok := v.issuers[name]
	if !ok {
		return nil, fmt.Errorf("the issuer %q is not one that the API trusts", truncate(name))
	}
	set := jwt.VerificationKeySet{Keys: make([]jwt.VerificationKey, 0, len(issuer.Keys))}
	for _, key := range issuer.Keys {
		set.Keys = append(set.Keys, key)
	}
	return set, nil
}

// truncate shortens a value of an unverified token for the log.
func truncate(s string) string {
	const most = 64
	if len(s) > most {
		return s[:most] + "..."
	}
	return s
}
