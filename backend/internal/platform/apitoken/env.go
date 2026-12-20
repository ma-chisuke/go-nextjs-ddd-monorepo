package apitoken

import (
	"crypto/ecdsa"
	"fmt"
	"strings"
)

// The variables of the environment that configure the tokens of a service.
// Each variable holds one key, as one PEM text, so that each key can be a
// secret of Secrets Manager of its own in AWS: Amazon ECS gives one secret to
// one variable, and Terraform, which makes a key without keeping it in its
// state, cannot join two into one variable. Which issuers an API trusts is no
// variable: its API document names them (Trust, TPL-0033).
//
// An API reads the public keys of each of its callers from two places, each
// a variable of its own: the first holds the public key of the private key
// with which the caller signs, and the API does not start without it; the
// second holds one more key while that key is replaced. The API accepts a
// token that either key verifies. The number is the place of a key, not its
// age, so a key is replaced in three changes of the environment, and every
// token that the caller signs stays valid throughout:
//
//  1. The new public key joins the API in the second place.
//  2. The two keys change places at the API, and the caller signs with the
//     new private key in SigningKeyVariable.
//  3. The old public key, now in the second place, goes, once no token that
//     the old private key signed lives.
const (
	// SigningKeyVariable holds the private key with which a service signs
	// the tokens of its calls to the APIs of other contexts: P-256, in PEM,
	// PKCS #8.
	SigningKeyVariable = "API_TOKEN_SIGNING_KEY"
)

// publicKeyPrefix, the place of a key, an underscore, and the name of an
// issuer in upper case with each hyphen an underscore, name the variable of
// a public key of the issuer, such as API_TOKEN_PUBLIC_KEY_1_WEB.
const publicKeyPrefix = "API_TOKEN_PUBLIC_KEY_"

// retiredPublicKeysPrefix and the name of an issuer named the variable that
// held one or two public keys of the issuer in one text, before each key had
// a variable of its own. An API refuses to start while it is set, so that an
// environment that was not changed fails, and does not run without the keys
// that it meant.
const retiredPublicKeysPrefix = "API_TOKEN_PUBLIC_KEYS_"

// PublicKeyVariables returns the names of the variables of the public keys
// of the issuer: the first place, which an API that trusts the issuer needs,
// and the second, which holds one more key while a key is replaced.
func PublicKeyVariables(issuer string) (first, second string) {
	name := variableName(issuer)
	return publicKeyPrefix + "1_" + name, publicKeyPrefix + "2_" + name
}

// variableName is the name of the issuer as a part of the name of a
// variable: in upper case, with each hyphen an underscore.
func variableName(issuer string) string {
	return strings.ToUpper(strings.ReplaceAll(issuer, "-", "_"))
}

// PublicKeys returns the public keys of the issuer with the name, the first
// and, while a key is replaced, the second, or an error that says why the
// issuer has none.
type PublicKeys func(issuer string) ([]*ecdsa.PublicKey, error)

// ReadPublicKeys returns the public keys of each issuer from the
// environment, in the variables PublicKeyVariables(issuer): the key of the
// first place, and the key of the second when that is set. Each variable
// holds exactly one public key of P-256 in PEM. Its errors name the variable
// that is missing or wrong, and never repeat its value. An issuer has an
// error as well with a key in the second place and none in the first, and
// while the variable of before, API_TOKEN_PUBLIC_KEYS_<ISSUER>, is set.
// It reads the variables of the issuer that it is asked for alone: a
// variable of another issuer changes nothing.
func ReadPublicKeys(getenv func(string) string) PublicKeys {
	return func(issuer string) ([]*ecdsa.PublicKey, error) {
		first, second := PublicKeyVariables(issuer)
		if retired := retiredPublicKeysPrefix + variableName(issuer); isSet(getenv(retired)) {
			return nil, fmt.Errorf("config: %s is no longer read: each public key of the issuer %s has a variable of its own, %s and, while a key is replaced, %s", retired, issuer, first, second)
		}
		firstText, secondText := getenv(first), getenv(second)
		if !isSet(firstText) {
			if isSet(secondText) {
				return nil, fmt.Errorf("config: %s is set, and %s is not: the first holds the public key of the issuer %s, and the second one more while that key is replaced", second, first, issuer)
			}
			return nil, fmt.Errorf("config: %s is not set: it holds the public key of the issuer %s, one key of P-256 in PEM", first, issuer)
		}
		key, err := publicKeyIn(first, firstText)
		if err != nil {
			return nil, err
		}
		keys := []*ecdsa.PublicKey{key}
		if !isSet(secondText) {
			return keys, nil
		}
		key, err = publicKeyIn(second, secondText)
		if err != nil {
			return nil, err
		}
		return append(keys, key), nil
	}
}

// isSet says whether a variable holds more than blanks.
func isSet(text string) bool {
	return strings.TrimSpace(text) != ""
}

// publicKeyIn reads the public key in the text of the variable.
func publicKeyIn(variable, text string) (*ecdsa.PublicKey, error) {
	key, err := ParsePublicKey(text)
	if err != nil {
		return nil, fmt.Errorf("config: %s does not hold one public key of P-256 in PEM: %w", variable, err)
	}
	return key, nil
}

// ReadSigner reads the private key of the issuer from SigningKeyVariable.
func ReadSigner(getenv func(string) string, issuer string) (*Signer, error) {
	text := getenv(SigningKeyVariable)
	if !isSet(text) {
		return nil, fmt.Errorf("config: %s is not set: it holds the private key with which %s signs the tokens of its calls to other APIs, P-256 in PEM, PKCS #8", SigningKeyVariable, issuer)
	}
	key, err := ParsePrivateKey(text)
	if err != nil {
		return nil, fmt.Errorf("config: %s does not hold a private key of P-256 in PEM, PKCS #8: %w", SigningKeyVariable, err)
	}
	return NewSigner(issuer, key)
}
