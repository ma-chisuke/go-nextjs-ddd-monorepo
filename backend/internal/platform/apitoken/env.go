package apitoken

import (
	"errors"
	"fmt"
	"strings"
)

// The variables of the environment that configure the tokens of a service.
// Terraform and Docker Compose write them as they are: a list, and one PEM
// text per variable.
const (
	// IssuersVariable names the issuers whose tokens an API accepts, each
	// with its kind, separated by commas: web:people,reservation:process.
	IssuersVariable = "API_TOKEN_ISSUERS"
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

// ReadVerifier reads the issuers that the API of the context audience
// accepts from the environment: IssuersVariable, and the variable of the
// public keys of each issuer. It fails with an error that names each
// variable that is missing or wrong, so that no API starts open.
func ReadVerifier(getenv func(string) string, audience string) (*Verifier, error) {
	list := getenv(IssuersVariable)
	if strings.TrimSpace(list) == "" {
		return nil, fmt.Errorf("config: %s is not set: it names the issuers whose tokens the API accepts, each with its kind, people or process, separated by commas, such as web:people,reservation:process", IssuersVariable)
	}
	var issuers []Issuer
	var errs []error
	for entry := range strings.SplitSeq(list, ",") {
		name, kind, ok := strings.Cut(strings.TrimSpace(entry), ":")
		issuer := Issuer{Name: name, Kind: IssuerKind(kind)}
		if !ok || !issuerName.MatchString(name) || (issuer.Kind != PeopleIssuer && issuer.Kind != ProcessIssuer) {
			errs = append(errs, fmt.Errorf("config: %s holds %q, which is not <issuer>:people or <issuer>:process, such as web:people", IssuersVariable, entry))
			continue
		}
		variable := PublicKeysVariable(name)
		text := getenv(variable)
		if strings.TrimSpace(text) == "" {
			errs = append(errs, fmt.Errorf("config: %s is not set: it holds the public keys of the issuer %s, one or two keys of P-256 in PEM", variable, name))
			continue
		}
		keys, err := ParsePublicKeys(text)
		if err != nil {
			errs = append(errs, fmt.Errorf("config: %s does not hold one or two public keys of P-256 in PEM: %w", variable, err))
			continue
		}
		issuer.Keys = keys
		issuers = append(issuers, issuer)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	verifier, err := NewVerifier(audience, issuers...)
	if err != nil {
		return nil, fmt.Errorf("config: %s: %w", IssuersVariable, err)
	}
	return verifier, nil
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
