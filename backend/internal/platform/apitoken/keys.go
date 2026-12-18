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

// mostKeys is how many public keys an issuer may have: the one that signs,
// and the one that it replaces, so that a key can be replaced without a gap.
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

// ParsePublicKeys reads one or two public keys of P-256 in PEM, one block
// after the other.
func ParsePublicKeys(text string) ([]*ecdsa.PublicKey, error) {
	var keys []*ecdsa.PublicKey
	rest := []byte(text)
	for strings.TrimSpace(string(rest)) != "" {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil || block.Type != publicKeyBlock {
			return nil, fmt.Errorf("key %d is not a PEM block %q", len(keys)+1, publicKeyBlock)
		}
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("key %d is not a public key: %w", len(keys)+1, err)
		}
		key, ok := parsed.(*ecdsa.PublicKey)
		if !ok || key.Curve != elliptic.P256() {
			return nil, fmt.Errorf("key %d is not an ECDSA key of P-256", len(keys)+1)
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 || len(keys) > mostKeys {
		return nil, fmt.Errorf("%d keys, where one or two are needed", len(keys))
	}
	return keys, nil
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
