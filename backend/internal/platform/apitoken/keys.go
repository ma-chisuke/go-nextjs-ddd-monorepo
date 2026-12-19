package apitoken

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

// mostKeys is how many public keys an API may hold for an issuer: the key
// of the first place, and the key of the second while a key is replaced, so
// that a key can be replaced without a gap (env.go).
const mostKeys = 2

// The types of the PEM blocks of the keys: a private key in PKCS #8, and a
// public key in the form of X.509 (SubjectPublicKeyInfo). Terraform's
// tls_private_key gives both, as private_key_pem_pkcs8 and public_key_pem.
const (
	privateKeyBlock = "PRIVATE KEY"
	publicKeyBlock  = "PUBLIC KEY"
)

// NewKey makes a private key of P-256, for the tests and the local system.
func NewKey() (*ecdsa.PrivateKey, error) {
	return ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
}

// ParsePrivateKey reads a private key of P-256 in PEM, PKCS #8. Its errors
// never repeat the key.
func ParsePrivateKey(text string) (*ecdsa.PrivateKey, error) {
	block, rest := pem.Decode([]byte(text))
	if block == nil || block.Type != privateKeyBlock {
		return nil, fmt.Errorf("no PEM block %q", privateKeyBlock)
	}
	if strings.TrimSpace(string(rest)) != "" {
		return nil, errors.New("more than one PEM block")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("the block is not a private key in PKCS #8")
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("the key is not an ECDSA key of P-256")
	}
	return key, nil
}

// ParsePublicKey reads one public key of P-256 in PEM, in the form of
// X.509. Its errors never repeat the key.
func ParsePublicKey(text string) (*ecdsa.PublicKey, error) {
	block, rest := pem.Decode([]byte(text))
	if block == nil || block.Type != publicKeyBlock {
		return nil, fmt.Errorf("no PEM block %q", publicKeyBlock)
	}
	if strings.TrimSpace(string(rest)) != "" {
		return nil, errors.New("more than one PEM block")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, errors.New("the block is not a public key")
	}
	key, ok := parsed.(*ecdsa.PublicKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("the key is not an ECDSA key of P-256")
	}
	return key, nil
}

// MarshalPrivateKey writes a private key in PEM, PKCS #8.
func MarshalPrivateKey(key *ecdsa.PrivateKey) (string, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: privateKeyBlock, Bytes: der})), nil
}

// MarshalPublicKey writes a public key in PEM.
func MarshalPublicKey(key *ecdsa.PublicKey) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: publicKeyBlock, Bytes: der})), nil
}
