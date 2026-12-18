package apitoken

import (
	"crypto/ecdsa"
	"fmt"
	"strings"
)

// The variables of the environment that configure the tokens of a service.
// Terraform and Docker Compose write them as they are: one PEM text per
// variable. Which issuers an API trusts is no variable: its API document
// names them (Trust, TPL-0033).
const (
	// PublicKeysPrefix and the name of an issuer, in upper case with each
	// hyphen an underscore, name the variable that holds the public keys of
	// the issuer, such as API_TOKEN_PUBLIC_KEYS_WEB: one or two keys of P-256
	// in PEM, one block after the other.
	PublicKeysPrefix = "API_TOKEN_PUBLIC_KEYS_"
	// SigningKeyVariable holds the private key with which a service signs
	// the tokens of its calls to the APIs of other contexts: P-256, in PEM,
	// PKCS #8.
	SigningKeyVariable = "API_TOKEN_SIGNING_KEY"
)

// PublicKeysVariable returns the name of the variable that holds the public
// keys of the issuer.
func PublicKeysVariable(issuer string) string {
	return PublicKeysPrefix + strings.ToUpper(strings.ReplaceAll(issuer, "-", "_"))
}

// PublicKeys returns the public keys of the issuer with the name, one or two
// keys of P-256, or an error that says why the issuer has none.
type PublicKeys func(issuer string) ([]*ecdsa.PublicKey, error)

// ReadPublicKeys returns the public keys of each issuer from the
// environment, in the variable PublicKeysVariable(issuer). Its errors name
// the variable that is missing or wrong, and never repeat its value.
func ReadPublicKeys(getenv func(string) string) PublicKeys {
	return func(issuer string) ([]*ecdsa.PublicKey, error) {
		variable := PublicKeysVariable(issuer)
		text := getenv(variable)
		if strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("config: %s is not set: it holds the public keys of the issuer %s, one or two keys of P-256 in PEM", variable, issuer)
		}
		keys, err := ParsePublicKeys(text)
		if err != nil {
			return nil, fmt.Errorf("config: %s does not hold one or two public keys of P-256 in PEM: %w", variable, err)
		}
		return keys, nil
	}
}

// ReadSigner reads the private key of the issuer from SigningKeyVariable.
func ReadSigner(getenv func(string) string, issuer string) (*Signer, error) {
	text := getenv(SigningKeyVariable)
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("config: %s is not set: it holds the private key with which %s signs the tokens of its calls to other APIs, P-256 in PEM, PKCS #8", SigningKeyVariable, issuer)
	}
	key, err := ParsePrivateKey(text)
	if err != nil {
		return nil, fmt.Errorf("config: %s does not hold a private key of P-256 in PEM, PKCS #8: %w", SigningKeyVariable, err)
	}
	return NewSigner(issuer, key)
}
