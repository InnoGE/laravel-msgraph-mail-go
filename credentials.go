package msgraphmail

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // Entra's x5t header is the SHA-1 thumbprint of the certificate.
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/youmark/pkcs8"
)

// credentials authenticate the client credentials grant with a client secret
// or a certificate's signed client assertion.
type credentials struct {
	secret     string
	thumbprint string
	key        *rsa.PrivateKey
}

func newCredentials(cfg Config) (credentials, error) {
	if cfg.Certificate == "" {
		if cfg.ClientSecret == "" {
			return credentials{}, ErrMissingCredentials
		}
		return credentials{secret: cfg.ClientSecret}, nil
	}
	if cfg.PrivateKey == "" {
		return credentials{}, ErrMissingPrivateKey
	}

	certificate, err := load(cfg.Certificate, "MICROSOFT_GRAPH_CERTIFICATE")
	if err != nil {
		return credentials{}, err
	}
	block := find(certificate, "CERTIFICATE")
	if block == nil {
		return credentials{}, invalid("MICROSOFT_GRAPH_CERTIFICATE holds no PEM certificate")
	}
	if _, err := x509.ParseCertificate(block.Bytes); err != nil {
		return credentials{}, invalid("MICROSOFT_GRAPH_CERTIFICATE isn't a valid X.509 certificate")
	}
	thumbprint := sha1.Sum(block.Bytes) //nolint:gosec // See the import.

	contents, err := load(cfg.PrivateKey, "MICROSOFT_GRAPH_PRIVATE_KEY")
	if err != nil {
		return credentials{}, err
	}
	key, err := privateKey(contents, cfg.KeyPassphrase)
	if err != nil {
		return credentials{}, err
	}

	return credentials{thumbprint: base64.RawURLEncoding.EncodeToString(thumbprint[:]), key: key}, nil
}

// load returns PEM content as given, or reads it from a local file. URLs
// are never fetched.
func load(value, name string) (string, error) {
	if strings.Contains(value, "-----BEGIN ") {
		return value, nil
	}
	if strings.Contains(value, "://") {
		return "", invalid(name + " must be PEM content or a local file path, not a URL")
	}
	contents, err := os.ReadFile(value)
	if err != nil {
		return "", invalid(name + " is neither PEM content nor a readable file")
	}

	return string(contents), nil
}

// find returns the first PEM block of the given type.
func find(contents, blockType string) *pem.Block {
	rest := []byte(contents)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil || block.Type == blockType {
			return block
		}
	}
}

// privateKey parses the first PEM private key in contents.
func privateKey(contents, passphrase string) (*rsa.PrivateKey, error) {
	rest := []byte(contents)
	for {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			return nil, invalid("MICROSOFT_GRAPH_PRIVATE_KEY holds no PEM private key")
		}
		var key any
		var err error
		switch block.Type {
		case "ENCRYPTED PRIVATE KEY":
			if passphrase == "" {
				return nil, invalid("the private key is encrypted: set MICROSOFT_GRAPH_KEY_PASSPHRASE")
			}
			if key, err = pkcs8.ParsePKCS8PrivateKey(block.Bytes, []byte(passphrase)); err != nil {
				return nil, invalid("the private key can't be decrypted with MICROSOFT_GRAPH_KEY_PASSPHRASE")
			}
		case "PRIVATE KEY":
			key, err = x509.ParsePKCS8PrivateKey(block.Bytes)
		case "RSA PRIVATE KEY":
			key, err = x509.ParsePKCS1PrivateKey(block.Bytes)
		default:
			continue
		}
		if err != nil {
			return nil, invalid("MICROSOFT_GRAPH_PRIVATE_KEY isn't a valid private key")
		}
		rsaKey, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, invalid("MICROSOFT_GRAPH_PRIVATE_KEY must be an RSA key")
		}

		return rsaKey, nil
	}
}

func invalid(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidCredentials, reason)
}

// form returns the token request's credential fields.
func (c credentials) form(clientID, endpoint string, now time.Time) (url.Values, error) {
	form := url.Values{
		"grant_type": {"client_credentials"},
		"client_id":  {clientID},
		"scope":      {"https://graph.microsoft.com/.default"},
	}
	if c.key == nil {
		form.Set("client_secret", c.secret)
		return form, nil
	}

	assertion, err := c.assertion(clientID, endpoint, now)
	if err != nil {
		return nil, err
	}
	form.Set("client_assertion_type", "urn:ietf:params:oauth:client-assertion-type:jwt-bearer")
	form.Set("client_assertion", assertion)

	return form, nil
}

// assertion returns the RS256 JWT that proves the app holds the certificate.
func (c credentials) assertion(clientID, endpoint string, now time.Time) (string, error) {
	// Maps of strings and numbers always encode.
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "x5t": c.thumbprint})
	claims, _ := json.Marshal(map[string]any{
		"aud": endpoint,
		"iss": clientID,
		"sub": clientID,
		"jti": rand.Text(),
		"nbf": now.Add(-time.Minute).Unix(),
		"iat": now.Add(-time.Minute).Unix(),
		"exp": now.Add(10 * time.Minute).Unix(),
	})

	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(nil, c.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("msgraphmail: couldn't sign the client assertion: %w", err)
	}

	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}
