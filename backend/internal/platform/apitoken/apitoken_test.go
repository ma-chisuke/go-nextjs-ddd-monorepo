package apitoken_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
)

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := apitoken.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func privatePEM(t *testing.T, key *ecdsa.PrivateKey) string {
	t.Helper()
	text, err := apitoken.MarshalPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func publicPEM(t *testing.T, key *ecdsa.PrivateKey) string {
	t.Helper()
	text, err := apitoken.MarshalPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// env returns a getenv over the variables.
func env(variables map[string]string) func(string) string {
	return func(name string) string { return variables[name] }
}

// unverified reads the claims of a token without checking it.
func unverified(t *testing.T, token string) (map[string]any, map[string]any) {
	t.Helper()
	parsed, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	if err != nil {
		t.Fatal(err)
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		t.Fatalf("the claims are %T", parsed.Claims)
	}
	return parsed.Header, claims
}

// lifetime is how long after iat the token ends, in seconds.
func lifetime(t *testing.T, token string) float64 {
	t.Helper()
	_, claims := unverified(t, token)
	iat, isNumber := claims["iat"].(float64)
	exp, alsoNumber := claims["exp"].(float64)
	if !isNumber || !alsoNumber {
		t.Fatalf("iat and exp are not numbers: %v", claims)
	}
	return exp - iat
}

func TestTheKeysGoThroughPEM(t *testing.T) {
	key := newKey(t)
	private, err := apitoken.ParsePrivateKey(privatePEM(t, key))
	if err != nil || !private.Equal(key) {
		t.Fatalf("the private key did not come back: %v", err)
	}
	public, err := apitoken.ParsePublicKey(publicPEM(t, key))
	if err != nil || !public.Equal(&key.PublicKey) {
		t.Fatalf("the public key did not come back: %v", err)
	}
}

func TestKeysThatAreRefused(t *testing.T) {
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(p384)
	if err != nil {
		t.Fatal(err)
	}
	p384Private := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	der, err = x509.MarshalPKIXPublicKey(&p384.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	p384Public := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err = x509.MarshalPKCS8PrivateKey(rsaKey)
	if err != nil {
		t.Fatal(err)
	}
	rsaPrivate := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	der, err = x509.MarshalPKIXPublicKey(&rsaKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	rsaPublic := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	key := newKey(t)
	der, err = x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	sec1 := string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}))

	for name, text := range map[string]string{
		"nothing":                    "",
		"no PEM":                     "a key",
		"a key of P-384":             p384Private,
		"a key of RSA":               rsaPrivate,
		"a key in SEC 1, not PKCS 8": sec1,
		"a public key":               publicPEM(t, key),
		"two private keys":           privatePEM(t, key) + privatePEM(t, key),
		"a block that is no key":     string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("no key")})),
	} {
		if _, err := apitoken.ParsePrivateKey(text); err == nil {
			t.Errorf("ParsePrivateKey accepted %s", name)
		}
	}
	for name, text := range map[string]string{
		"nothing":                "\n",
		"no PEM":                 "a key",
		"a key of P-384":         p384Public,
		"a key of RSA":           rsaPublic,
		"a private key":          privatePEM(t, key),
		"two keys":               publicPEM(t, key) + publicPEM(t, newKey(t)),
		"the same key, twice":    strings.Repeat(publicPEM(t, key), 2),
		"a key and no PEM":       publicPEM(t, key) + "a key",
		"a block that is no key": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: []byte("no key")})),
	} {
		if _, err := apitoken.ParsePublicKey(text); err == nil {
			t.Errorf("ParsePublicKey accepted %s", name)
		}
	}
}

func TestASignerMakesTheTokensThatAVerifierAccepts(t *testing.T) {
	web, reservation := newKey(t), newKey(t)
	verifier, err := apitoken.NewVerifier("facility",
		apitoken.Issuer{Name: apitoken.Web, Keys: []*ecdsa.PublicKey{&web.PublicKey}},
		apitoken.Issuer{Name: "reservation", Keys: []*ecdsa.PublicKey{&reservation.PublicKey}},
	)
	if err != nil {
		t.Fatal(err)
	}
	webSigner, err := apitoken.NewSigner(apitoken.Web, web)
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now().Unix()
	token, err := webSigner.Person("facility", "person-1", "person-1@example.com", nil, apitoken.Lifetime)
	if err != nil {
		t.Fatal(err)
	}
	header, claims := unverified(t, token)
	if header["alg"] != "ES256" {
		t.Errorf("got the algorithm %v, want ES256", header["alg"])
	}
	iat, _ := claims["iat"].(float64)
	exp, _ := claims["exp"].(float64)
	roles, isList := claims["roles"].([]any)
	if claims["iss"] != "web" || claims["aud"] != "facility" || claims["sub"] != "person-1" || claims["email"] != "person-1@example.com" ||
		int64(iat) < before || exp-iat != 60 || !isList || len(roles) != 0 {
		t.Errorf("got the claims %v, want web, facility, person-1 with the address, no roles, and an end a minute after iat", claims)
	}
	caller, err := verifier.Verify(token)
	if err != nil || caller.Kind != apitoken.Person || caller.ID != "person-1" || caller.Email != "person-1@example.com" ||
		caller.Roles == nil || len(caller.Roles) != 0 {
		t.Errorf("got %+v, %v, want the person person-1 with the address, without roles", caller, err)
	}

	token, err = webSigner.Person("facility", "person-2", "person-2@example.com", []string{"staff"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if caller, err := verifier.Verify(token); err != nil || caller.ID != "person-2" || strings.Join(caller.Roles, ",") != "staff" {
		t.Errorf("got %+v, %v, want person-2 with the role staff", caller, err)
	}
	if got := lifetime(t, token); got != 3600 {
		t.Errorf("a token for an hour ends %v seconds after it was signed", got)
	}

	processSigner, err := apitoken.NewSigner("reservation", reservation)
	if err != nil {
		t.Fatal(err)
	}
	token, err = processSigner.Process("facility", apitoken.Lifetime)
	if err != nil {
		t.Fatal(err)
	}
	if _, claims := unverified(t, token); claims["sub"] != "reservation" || claims["email"] != nil || claims["roles"] != nil {
		t.Errorf("got the claims %v, want the subject reservation, no address, and no roles", claims)
	}
	if caller, err := verifier.Verify(token); err != nil || caller.Kind != apitoken.Process || caller.ID != "reservation" || caller.Email != "" {
		t.Errorf("got %+v, %v, want the process of reservation", caller, err)
	}
	// A token that ended a minute ago, and one for another API.
	for _, sign := range []func() (string, error){
		func() (string, error) { return processSigner.Process("facility", -time.Minute) },
		func() (string, error) { return processSigner.Process("reservation", apitoken.Lifetime) },
	} {
		token, err := sign()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := verifier.Verify(token); err == nil {
			t.Errorf("the verifier accepted %s", token)
		}
	}
}

// A signer signs no token that no API would accept.
func TestSignerRefusesATokenForNoOne(t *testing.T) {
	t.Parallel()
	signer, err := apitoken.NewSigner("web", newKey(t))
	if err != nil {
		t.Fatal(err)
	}
	for name, sign := range map[string]func() (string, error){
		"an audience in upper case": func() (string, error) { return signer.Process("Facility", apitoken.Lifetime) },
		"no audience": func() (string, error) {
			return signer.Person("", "person-1", "person-1@example.com", nil, apitoken.Lifetime)
		},
		"no person": func() (string, error) {
			return signer.Person("facility", "", "person-1@example.com", nil, apitoken.Lifetime)
		},
		"a person without an email address": func() (string, error) {
			return signer.Person("facility", "person-1", "", nil, apitoken.Lifetime)
		},
	} {
		if token, err := sign(); err == nil {
			t.Errorf("%s: the signer signed %s", name, token)
		}
	}
}

func TestAuthorizeGivesEachRequestANewTokenOfTheProcess(t *testing.T) {
	key := newKey(t)
	signer, err := apitoken.NewSigner("reservation", key)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := apitoken.NewVerifier("facility", apitoken.Issuer{Name: "reservation", Keys: []*ecdsa.PublicKey{&key.PublicKey}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://facility:8080/rooms", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := signer.Authorize("facility")(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	scheme, token, _ := strings.Cut(req.Header.Get("Authorization"), " ")
	if scheme != "Bearer" {
		t.Fatalf("got the header Authorization %q, want a bearer token", req.Header.Get("Authorization"))
	}
	if caller, err := verifier.Verify(token); err != nil || caller.Kind != apitoken.Process || caller.ID != "reservation" {
		t.Errorf("got %+v, %v, want the process of reservation", caller, err)
	}
	if got := lifetime(t, token); got != 60 {
		t.Errorf("the token of a call ends %v seconds after it was signed, not 60", got)
	}
}

func TestNewSignerAndNewVerifierRefuseWhatTheyCannotUse(t *testing.T) {
	key := newKey(t)
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apitoken.NewSigner("Web", key); err == nil {
		t.Error("NewSigner accepted an issuer in upper case")
	}
	if _, err := apitoken.NewSigner("web", p384); err == nil {
		t.Error("NewSigner accepted a key of P-384")
	}
	if _, err := apitoken.NewSigner("web", nil); err == nil {
		t.Error("NewSigner accepted no key")
	}
	keys := []*ecdsa.PublicKey{&key.PublicKey}
	for name, issuers := range map[string][]apitoken.Issuer{
		"no issuer":        nil,
		"a name":           {{Name: "Web", Keys: keys}},
		"no key":           {{Name: "web"}},
		"three keys":       {{Name: "web", Keys: append(keys, keys[0], keys[0])}},
		"a key of P-384":   {{Name: "web", Keys: []*ecdsa.PublicKey{&p384.PublicKey}}},
		"a nil key":        {{Name: "web", Keys: []*ecdsa.PublicKey{nil}}},
		"an issuer, twice": {{Name: "web", Keys: keys}, {Name: "web", Keys: keys}},
	} {
		if _, err := apitoken.NewVerifier("facility", issuers...); err == nil {
			t.Errorf("NewVerifier accepted %s", name)
		}
	}
	if _, err := apitoken.NewVerifier("", apitoken.Issuer{Name: "web", Keys: keys}); err == nil {
		t.Error("NewVerifier accepted no audience")
	}
}

func TestTheKindOfAnIssuerFollowsFromItsName(t *testing.T) {
	t.Parallel()
	for issuer, want := range map[string]apitoken.IssuerKind{
		"web":         apitoken.PeopleIssuer,
		"reservation": apitoken.ProcessIssuer,
		"webhooks":    apitoken.ProcessIssuer,
	} {
		if got := apitoken.KindOf(issuer); got != want {
			t.Errorf("KindOf(%q) = %s, want %s", issuer, got, want)
		}
	}
}

// firstPlace and secondPlace name the variables of the public keys of the
// issuer, in the first place and in the second.
func firstPlace(issuer string) string {
	first, _ := apitoken.PublicKeyVariables(issuer)
	return first
}

func secondPlace(issuer string) string {
	_, second := apitoken.PublicKeyVariables(issuer)
	return second
}

// personToken is a token of a person for the API of Facility, which the
// issuer signed with the key.
func personToken(t *testing.T, issuer string, key *ecdsa.PrivateKey) string {
	t.Helper()
	signer, err := apitoken.NewSigner(issuer, key)
	if err != nil {
		t.Fatal(err)
	}
	token, err := signer.Person("facility", "person-1", "person-1@example.com", nil, apitoken.Lifetime)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestTheVariablesOfThePublicKeysOfAnIssuer(t *testing.T) {
	t.Parallel()
	for issuer, want := range map[string][2]string{
		"web":          {"API_TOKEN_PUBLIC_KEY_1_WEB", "API_TOKEN_PUBLIC_KEY_2_WEB"},
		"room-service": {"API_TOKEN_PUBLIC_KEY_1_ROOM_SERVICE", "API_TOKEN_PUBLIC_KEY_2_ROOM_SERVICE"},
	} {
		if first, second := apitoken.PublicKeyVariables(issuer); first != want[0] || second != want[1] {
			t.Errorf("got the variables %s and %s for the issuer %s, want %s and %s", first, second, issuer, want[0], want[1])
		}
	}
}

// ReadPublicKeys gives the key of the first place, and the key of the
// second after it when that is set.
func TestReadPublicKeysGivesTheKeyOfEachPlace(t *testing.T) {
	key, other := newKey(t), newKey(t)
	keys, err := apitoken.ReadPublicKeys(env(map[string]string{firstPlace("web"): publicPEM(t, key)}))("web")
	if err != nil || len(keys) != 1 || !keys[0].Equal(&key.PublicKey) {
		t.Errorf("the first place alone: got %d keys, %v, want the key", len(keys), err)
	}
	keys, err = apitoken.ReadPublicKeys(env(map[string]string{
		firstPlace("web"):  publicPEM(t, key),
		secondPlace("web"): publicPEM(t, other),
	}))("web")
	if err != nil || len(keys) != 2 || !keys[0].Equal(&key.PublicKey) || !keys[1].Equal(&other.PublicKey) {
		t.Errorf("both places: got %d keys, %v, want the key of the first place, then that of the second", len(keys), err)
	}
}

// A verifier that trusts the callers of an API document with the keys of the
// environment accepts the tokens of those callers, each as its kind, and no
// token of another issuer, though its keys are in the environment too. The
// variables of an issuer that the document does not name change nothing,
// also those that would stop the API for a caller.
func TestTrustAcceptsTheCallersAlone(t *testing.T) {
	web, reservation, notification := newKey(t), newKey(t), newKey(t)
	keys := apitoken.ReadPublicKeys(env(map[string]string{
		firstPlace("web"):                    publicPEM(t, web),
		firstPlace("reservation"):            publicPEM(t, reservation),
		firstPlace("notification"):           publicPEM(t, notification),
		"API_TOKEN_PUBLIC_KEYS_NOTIFICATION": publicPEM(t, notification),
		secondPlace("billing"):               publicPEM(t, notification),
	}))
	verifier, err := apitoken.Trust("facility", []string{"reservation", "web"}, keys)
	if err != nil {
		t.Fatal(err)
	}
	for _, signer := range []struct {
		issuer string
		key    *ecdsa.PrivateKey
		want   apitoken.CallerKind
	}{{"web", web, apitoken.Person}, {"reservation", reservation, apitoken.Process}} {
		s, err := apitoken.NewSigner(signer.issuer, signer.key)
		if err != nil {
			t.Fatal(err)
		}
		token, err := s.Person("facility", signer.issuer, "person-1@example.com", nil, apitoken.Lifetime)
		if err != nil {
			t.Fatal(err)
		}
		if caller, err := verifier.Verify(token); err != nil || caller.Kind != signer.want {
			t.Errorf("a token of %s: got %+v, %v, want a %s", signer.issuer, caller, err, signer.want)
		}
	}
	s, err := apitoken.NewSigner("notification", notification)
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.Process("facility", apitoken.Lifetime)
	if err != nil {
		t.Fatal(err)
	}
	if caller, err := verifier.Verify(token); err == nil {
		t.Errorf("the verifier accepted %+v, an issuer that is no caller", caller)
	}
}

// A key is replaced in three changes of the environment of the API (env.go):
// the new key joins in the second place, the two change places, and the old
// one goes. A token that the old key signed is accepted in each state that
// names the old key, and one that the new key signed in each state that
// names the new key: while both are named, a token signed with either is
// accepted, whichever key the caller signs with.
func TestAKeyIsReplacedWithoutAGap(t *testing.T) {
	old, next := newKey(t), newKey(t)
	first, second := apitoken.PublicKeyVariables("web")
	for _, state := range []struct {
		name                    string
		variables               map[string]string
		acceptsOld, acceptsNext bool
	}{
		{"before", map[string]string{first: publicPEM(t, old)}, true, false},
		{"the new key joins in the second place", map[string]string{first: publicPEM(t, old), second: publicPEM(t, next)}, true, true},
		{"the two change places", map[string]string{first: publicPEM(t, next), second: publicPEM(t, old)}, true, true},
		{"the old key goes", map[string]string{first: publicPEM(t, next)}, false, true},
	} {
		verifier, err := apitoken.Trust("facility", []string{"web"}, apitoken.ReadPublicKeys(env(state.variables)))
		if err != nil {
			t.Fatalf("%s: %v", state.name, err)
		}
		for _, signed := range []struct {
			by   string
			key  *ecdsa.PrivateKey
			want bool
		}{{"the old key", old, state.acceptsOld}, {"the new key", next, state.acceptsNext}} {
			if _, err := verifier.Verify(personToken(t, "web", signed.key)); (err == nil) != signed.want {
				t.Errorf("%s: a token signed with %s: got %v, want it accepted: %t", state.name, signed.by, err, signed.want)
			}
		}
	}
}

// ReadPublicKeys refuses each variable that does not hold exactly one public
// key of P-256, a key in the second place without one in the first, and the
// variable of before, and its error names the variables and repeats no key.
func TestReadPublicKeysRefusesWhatIsNotOneKeyInEachPlace(t *testing.T) {
	key := publicPEM(t, newKey(t))
	other := publicPEM(t, newKey(t))
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&p384.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	p384Public := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err = x509.MarshalPKIXPublicKey(&rsaKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	rsaPublic := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	noKey := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: []byte("no key")}))
	first, second := firstPlace("web"), secondPlace("web")
	const (
		notSet       = "config: API_TOKEN_PUBLIC_KEY_1_WEB is not set: it holds the public key of the issuer web, one key of P-256 in PEM"
		firstNotOne  = "config: API_TOKEN_PUBLIC_KEY_1_WEB does not hold one public key of P-256 in PEM: "
		secondNotOne = "config: API_TOKEN_PUBLIC_KEY_2_WEB does not hold one public key of P-256 in PEM: "
		retired      = "config: API_TOKEN_PUBLIC_KEYS_WEB is no longer read: each public key of the issuer web has a variable of its own, API_TOKEN_PUBLIC_KEY_1_WEB and, while a key is replaced, API_TOKEN_PUBLIC_KEY_2_WEB"
	)
	for _, tt := range []struct {
		name      string
		issuer    string
		variables map[string]string
		want      string
	}{
		{"no key", "web", nil, notSet},
		{"a blank key", "web", map[string]string{first: " \n"}, notSet},
		{"two keys in the first place", "web", map[string]string{first: key + other}, firstNotOne + "more than one PEM block"},
		{"two keys in the second place", "web", map[string]string{first: key, second: other + key}, secondNotOne + "more than one PEM block"},
		{"a key of P-384", "web", map[string]string{first: p384Public}, firstNotOne + "the key is not an ECDSA key of P-256"},
		{"a key of RSA in the second place", "web", map[string]string{first: key, second: rsaPublic}, secondNotOne + "the key is not an ECDSA key of P-256"},
		{"a private key", "web", map[string]string{first: privatePEM(t, newKey(t))}, firstNotOne + `no PEM block "PUBLIC KEY"`},
		{"a block that is no key", "web", map[string]string{first: noKey}, firstNotOne + "the block is not a public key"},
		{"a second key without a first", "web", map[string]string{second: key},
			"config: API_TOKEN_PUBLIC_KEY_2_WEB is set, and API_TOKEN_PUBLIC_KEY_1_WEB is not: the first holds the public key of the issuer web, and the second one more while that key is replaced"},
		{"the variable of before", "web", map[string]string{"API_TOKEN_PUBLIC_KEYS_WEB": key}, retired},
		{"the variable of before beside the new ones", "web", map[string]string{"API_TOKEN_PUBLIC_KEYS_WEB": key, first: key, second: other}, retired},
		{"the variable of before of an issuer with a hyphen", "room-service", map[string]string{"API_TOKEN_PUBLIC_KEYS_ROOM_SERVICE": key, firstPlace("room-service"): key},
			"config: API_TOKEN_PUBLIC_KEYS_ROOM_SERVICE is no longer read: each public key of the issuer room-service has a variable of its own, API_TOKEN_PUBLIC_KEY_1_ROOM_SERVICE and, while a key is replaced, API_TOKEN_PUBLIC_KEY_2_ROOM_SERVICE"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			keys, err := apitoken.ReadPublicKeys(env(tt.variables))(tt.issuer)
			if err == nil {
				t.Fatalf("got %d keys, want the error %q", len(keys), tt.want)
			}
			if err.Error() != tt.want {
				t.Errorf("got the error %q, want %q", err, tt.want)
			}
		})
	}

	// The error of a key that does not parse keeps its cause.
	_, err = apitoken.ReadPublicKeys(env(map[string]string{first: "a key"}))("web")
	if err == nil || errors.Unwrap(err) == nil {
		t.Errorf("got %v, want an error that wraps why the key does not parse", err)
	}
}

// The kind that follows from the name of the issuer decides what its token
// must hold: a token of web names the email address of its person, and a
// token of a context names that context as its subject.
func TestVerifyAsksEachKindForWhatItsTokensHold(t *testing.T) {
	web, reservation := newKey(t), newKey(t)
	keys := apitoken.ReadPublicKeys(env(map[string]string{
		firstPlace("web"):         publicPEM(t, web),
		firstPlace("reservation"): publicPEM(t, reservation),
	}))
	verifier, err := apitoken.Trust("facility", []string{"reservation", "web"}, keys)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sign := func(key *ecdsa.PrivateKey, issuer, subject string, email any) string {
		t.Helper()
		claims := jwt.MapClaims{"iss": issuer, "aud": "facility", "sub": subject, "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()}
		if email != nil {
			claims["email"] = email
		}
		token, err := jwt.NewWithClaims(jwt.SigningMethodES256, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	for _, tt := range []struct {
		name, token, want string
	}{
		{"a person without an email address", sign(web, "web", "person-1", nil), "names no email address"},
		{"a person with an empty email address", sign(web, "web", "person-1", ""), "names no email address"},
		{"a process that names another subject", sign(reservation, "reservation", "person-1", nil), "names another subject"},
	} {
		if caller, err := verifier.Verify(tt.token); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: got %+v, %v, want an error that %s", tt.name, caller, err, tt.want)
		}
	}
	person, err := verifier.Verify(sign(web, "web", "person-1", "person-1@example.com"))
	if err != nil || person.Kind != apitoken.Person || person.ID != "person-1" || person.Email != "person-1@example.com" {
		t.Errorf("a person: got %+v, %v", person, err)
	}
	process, err := verifier.Verify(sign(reservation, "reservation", "reservation", "someone@example.com"))
	if err != nil || process.Kind != apitoken.Process || process.ID != "reservation" || process.Email != "" {
		t.Errorf("a process: got %+v, %v", process, err)
	}
}

// Trust names each caller whose keys the environment lacks or holds wrong,
// and the callers that no verifier takes.
func TestTrustNamesEachCallerWithoutKeys(t *testing.T) {
	key := publicPEM(t, newKey(t))
	webKey, reservationKey := firstPlace("web"), firstPlace("reservation")
	tests := []struct {
		name      string
		callers   []string
		variables map[string]string
		want      []string
	}{
		{"no caller", nil, map[string]string{webKey: key}, []string{"no issuer"}},
		{"a caller without a key, and a key that does not parse", []string{"web", "reservation"},
			map[string]string{reservationKey: "a key"},
			[]string{"API_TOKEN_PUBLIC_KEY_1_WEB is not set", "the issuer web", "API_TOKEN_PUBLIC_KEY_1_RESERVATION does not hold"}},
		{"a caller with the variable of before", []string{"web", "reservation"},
			map[string]string{webKey: key, reservationKey: key, "API_TOKEN_PUBLIC_KEYS_RESERVATION": key},
			[]string{"API_TOKEN_PUBLIC_KEYS_RESERVATION is no longer read", "API_TOKEN_PUBLIC_KEY_1_RESERVATION", "API_TOKEN_PUBLIC_KEY_2_RESERVATION"}},
		{"a caller in upper case", []string{"Web"}, map[string]string{webKey: key}, []string{`"Web"`}},
		{"a caller twice", []string{"web", "web"}, map[string]string{webKey: key}, []string{"web", "named twice"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := apitoken.Trust("facility", tt.callers, apitoken.ReadPublicKeys(env(tt.variables)))
			if err == nil {
				t.Fatal("Trust accepted the callers")
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error does not say %q: %v", want, err)
				}
			}
			if strings.Contains(err.Error(), "BEGIN") {
				t.Errorf("the error repeats a key: %v", err)
			}
		})
	}
}

func TestReadSigner(t *testing.T) {
	key := newKey(t)
	signer, err := apitoken.ReadSigner(env(map[string]string{"API_TOKEN_SIGNING_KEY": privatePEM(t, key)}), "reservation")
	if err != nil {
		t.Fatal(err)
	}
	token, err := signer.Process("facility", apitoken.Lifetime)
	if err != nil {
		t.Fatal(err)
	}
	if _, claims := unverified(t, token); claims["iss"] != "reservation" {
		t.Errorf("got the issuer %v, want reservation", claims["iss"])
	}
	secret := privatePEM(t, newKey(t))
	for name, value := range map[string]string{"no key": "", "a public key": publicPEM(t, key), "a key cut short": secret[:len(secret)/2]} {
		_, err := apitoken.ReadSigner(env(map[string]string{"API_TOKEN_SIGNING_KEY": value}), "reservation")
		if err == nil || !strings.Contains(err.Error(), "API_TOKEN_SIGNING_KEY") {
			t.Errorf("%s: got %v, want an error that names API_TOKEN_SIGNING_KEY", name, err)
		}
		if err != nil && value != "" && strings.Contains(err.Error(), strings.Split(value, "\n")[1]) {
			t.Errorf("%s: the error repeats the key: %v", name, err)
		}
	}
}

func TestTheCallerTravelsInTheContext(t *testing.T) {
	if _, ok := apitoken.CallerFrom(context.Background()); ok {
		t.Error("a context without a caller has one")
	}
	want := apitoken.Caller{Kind: apitoken.Person, ID: "person-1", Email: "person-1@example.com", Roles: []string{"staff"}}
	got, ok := apitoken.CallerFrom(apitoken.WithCaller(context.Background(), want))
	if !ok || got.Kind != want.Kind || got.ID != want.ID || got.Email != want.Email || strings.Join(got.Roles, ",") != "staff" {
		t.Errorf("got %+v, %v, want %+v", got, ok, want)
	}
}
