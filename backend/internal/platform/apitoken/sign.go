package apitoken

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"fmt"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Signer signs the tokens of one issuer with its private key.
type Signer struct {
	issuer string
	key    *ecdsa.PrivateKey
	now    func() time.Time
}

// NewSigner returns the signer of the issuer, with a private key of P-256.
func NewSigner(issuer string, key *ecdsa.PrivateKey) (*Signer, error) {
	if !issuerName.MatchString(issuer) {
		return nil, fmt.Errorf("apitoken: the issuer %q is not web or the name of a context", issuer)
	}
	if key == nil || key.Curve != elliptic.P256() {
		return nil, fmt.Errorf("apitoken: the key of the issuer %s is not an ECDSA key of P-256", issuer)
	}
	return &Signer{issuer: issuer, key: key, now: time.Now}, nil
}

// Process returns a token of the process of the issuer, a context, for a
// call of the API of the context audience: its subject is the issuer, and it
// has no address and no roles. It ends after lifetime, which is Lifetime for
// a call.
func (s *Signer) Process(audience string, lifetime time.Duration) (string, error) {
	return s.sign(audience, s.issuer, "", nil, lifetime)
}

// Person returns a token in which the issuer, which speaks for people, names
// the person with the id, the email address, and the roles, for a call of the
// API of the context audience. It ends after lifetime.
//
// Only the server of Next.js signs such tokens in an environment, as the
// issuer web. In Go, the tests and the local system sign them.
func (s *Signer) Person(audience, id, email string, roles []string, lifetime time.Duration) (string, error) {
	// No API would accept a token of a person without an address.
	if email == "" {
		return "", fmt.Errorf("apitoken: a token of %s for %s names a person without an email address", s.issuer, audience)
	}
	if roles == nil {
		roles = []string{}
	}
	return s.sign(audience, id, email, roles, lifetime)
}

// sign signs a token of the subject. A token of a person has an address and
// a list of roles, and a token of a process neither: email is empty, and
// roles nil.
func (s *Signer) sign(audience, subject, email string, roles []string, lifetime time.Duration) (string, error) {
	// No API would accept such a token.
	if !issuerName.MatchString(audience) {
		return "", fmt.Errorf("apitoken: the audience %q is not the name of a context", audience)
	}
	if subject == "" {
		return "", fmt.Errorf("apitoken: a token of %s for %s names no one", s.issuer, audience)
	}
	issued := s.now()
	claims := jwt.MapClaims{
		"iss": s.issuer,
		"aud": audience,
		"sub": subject,
		"iat": issued.Unix(),
		"exp": issued.Add(lifetime).Unix(),
	}
	if email != "" {
		claims["email"] = email
	}
	if roles != nil {
		claims["roles"] = roles
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodES256, claims).SignedString(s.key)
	if err != nil {
		return "", fmt.Errorf("apitoken: sign a token of %s for %s: %w", s.issuer, audience, err)
	}
	return token, nil
}

// Authorize returns a function that gives each request to the API of the
// context audience a new token of the process of the issuer, in the header
// Authorization. A client that oapi-codegen generates takes it as a request
// editor (WithRequestEditorFn).
func (s *Signer) Authorize(audience string) func(context.Context, *http.Request) error {
	return func(_ context.Context, req *http.Request) error {
		token, err := s.Process(audience, Lifetime)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		return nil
	}
}
