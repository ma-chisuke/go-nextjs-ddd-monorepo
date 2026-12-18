package apitest

import (
	"crypto/ecdsa"
	"net/http"
	"sync"
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
)

// PersonID is the id of the person in whose name a client calls, in a token
// of the issuer web.
const PersonID = "apitest-person"

// Email returns the email address of the person with the id in the tokens of
// a client: the id at example.com, a domain that no mail reaches (RFC 2606).
// The person PersonID has the address Email(PersonID).
func Email(person string) string {
	return person + "@example.com"
}

// The private key of each issuer in the tests of this process, made when a
// test first asks for it.
var (
	keysMu sync.Mutex
	keys   = map[string]*ecdsa.PrivateKey{}
)

func keyOf(tb testing.TB, issuer string) *ecdsa.PrivateKey {
	tb.Helper()
	keysMu.Lock()
	defer keysMu.Unlock()
	key, ok := keys[issuer]
	if !ok {
		var err error
		if key, err = apitoken.NewKey(); err != nil {
			tb.Fatalf("apitest: cannot make a key for the issuer %s: %v", issuer, err)
		}
		keys[issuer] = key
	}
	return key
}

// Signer returns a signer of the issuer, with the key that this package made
// for the issuer in the tests of this process.
func Signer(tb testing.TB, issuer string) *apitoken.Signer {
	tb.Helper()
	signer, err := apitoken.NewSigner(issuer, keyOf(tb, issuer))
	if err != nil {
		tb.Fatalf("apitest: %v", err)
	}
	return signer
}

// Verifier returns the verifier of the API of the context audience in a
// test. It accepts the tokens of web, which speaks for people, and of each
// context in processes, as processes, signed with the keys of Signer.
func Verifier(tb testing.TB, audience string, processes ...string) *apitoken.Verifier {
	tb.Helper()
	issuers := []apitoken.Issuer{{Name: apitoken.Web, Kind: apitoken.PeopleIssuer, Keys: []*ecdsa.PublicKey{&keyOf(tb, apitoken.Web).PublicKey}}}
	for _, process := range processes {
		issuers = append(issuers, apitoken.Issuer{Name: process, Kind: apitoken.ProcessIssuer, Keys: []*ecdsa.PublicKey{&keyOf(tb, process).PublicKey}})
	}
	verifier, err := apitoken.NewVerifier(audience, issuers...)
	if err != nil {
		tb.Fatalf("apitest: %v", err)
	}
	return verifier
}

// WithoutToken sends the request without the header Authorization.
func WithoutToken() Option {
	return func(r *http.Request) { r.Header.Del("Authorization") }
}

// Bearer sends the request with the token in the header Authorization, in
// place of the token of the client.
func Bearer(token string) Option {
	return Header("Authorization", "Bearer "+token)
}
