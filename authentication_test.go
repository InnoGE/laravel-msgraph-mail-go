package msgraphmail_test

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/youmark/pkcs8"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"

	msgraphmail "github.com/InnoGE/laravel-msgraph-mail-go"
)

type certificate struct {
	key  *rsa.PrivateKey
	der  []byte
	cert string
}

func newCertificate(t testing.TB) certificate {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "msgraphmail test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	return certificate{key: key, der: der, cert: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}
}

func (c certificate) pkcs8(t testing.TB) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(c.key)
	if err != nil {
		t.Fatal(err)
	}

	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func (c certificate) pkcs1() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(c.key)}))
}

func (c certificate) encrypted(t testing.TB, passphrase string) string {
	t.Helper()
	der, err := pkcs8.MarshalPrivateKey(c.key, []byte(passphrase), nil)
	if err != nil {
		t.Fatal(err)
	}

	return string(pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: der}))
}

func certificateConfig(cert, key string) msgraphmail.Config {
	return msgraphmail.Config{TenantID: "tenant-id", ClientID: "client-id", Certificate: cert, PrivateKey: key}
}

// sendWithCertificate sends a mail authenticated with the certificate
// settings and returns the token request's form.
func sendWithCertificate(t *testing.T, vars map[string]string) url.Values {
	t.Helper()
	vars["MICROSOFT_GRAPH_CLIENT_SECRET"] = ""
	client := newApp(t, laraveltest.Env(vars))
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	if err := send(t, client, mail.Message{Text: "Hi"}); err != nil {
		t.Fatal(err)
	}

	tokens := sentTo(graph, tokenURL)
	if len(tokens) != 1 {
		t.Fatalf("got %d token requests, want 1", len(tokens))
	}
	form, err := url.ParseQuery(string(tokens[0].Body))
	if err != nil {
		t.Fatal(err)
	}

	return form
}

// verifyAssertion checks the client assertion's header, claims and RS256
// signature against the certificate.
func verifyAssertion(t *testing.T, c certificate, form url.Values) {
	t.Helper()
	if form.Get("client_assertion_type") != "urn:ietf:params:oauth:client-assertion-type:jwt-bearer" || form.Has("client_secret") {
		t.Fatalf("got form %v, want a client assertion and no secret", form)
	}

	parts := strings.Split(form.Get("client_assertion"), ".")
	if len(parts) != 3 {
		t.Fatalf("got %d JWT parts, want 3", len(parts))
	}
	decode := func(part string, into any) {
		t.Helper()
		raw, err := base64.RawURLEncoding.DecodeString(part)
		if err != nil {
			t.Fatal(err)
		}
		if into != nil {
			if err := json.Unmarshal(raw, into); err != nil {
				t.Fatal(err)
			}
		}
	}

	var header map[string]string
	decode(parts[0], &header)
	thumbprint := sha1.Sum(c.der)
	if header["alg"] != "RS256" || header["typ"] != "JWT" || header["x5t"] != base64.RawURLEncoding.EncodeToString(thumbprint[:]) {
		t.Errorf("got header %v", header)
	}

	var claims struct {
		Aud, Iss, Sub, Jti string
		Nbf, Iat, Exp      int64
	}
	decode(parts[1], &claims)
	if claims.Aud != tokenURL || claims.Iss != "client-id" || claims.Sub != "client-id" || claims.Jti == "" || claims.Exp-claims.Nbf != 660 || claims.Iat != claims.Nbf {
		t.Errorf("got claims %+v", claims)
	}

	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&c.key.PublicKey, crypto.SHA256, digest[:], signature); err != nil {
		t.Errorf("the signature doesn't verify: %v", err)
	}
}

func TestSignsAClientAssertionWithAPKCS8Key(t *testing.T) {
	c := newCertificate(t)

	form := sendWithCertificate(t, map[string]string{"MICROSOFT_GRAPH_CERTIFICATE": c.cert, "MICROSOFT_GRAPH_PRIVATE_KEY": c.pkcs8(t)})

	verifyAssertion(t, c, form)
}

func TestSignsWithAnRSAKey(t *testing.T) {
	c := newCertificate(t)

	form := sendWithCertificate(t, map[string]string{"MICROSOFT_GRAPH_CERTIFICATE": c.cert, "MICROSOFT_GRAPH_PRIVATE_KEY": c.pkcs1()})

	verifyAssertion(t, c, form)
}

func TestSignsWithAnEncryptedKeyAndItsPassphrase(t *testing.T) {
	c := newCertificate(t)

	form := sendWithCertificate(t, map[string]string{
		"MICROSOFT_GRAPH_CERTIFICATE":    c.cert,
		"MICROSOFT_GRAPH_PRIVATE_KEY":    c.encrypted(t, "secret passphrase"),
		"MICROSOFT_GRAPH_KEY_PASSPHRASE": "secret passphrase",
	})

	verifyAssertion(t, c, form)
}

func TestReadsTheCertificateAndKeyFromFiles(t *testing.T) {
	c := newCertificate(t)
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, []byte(c.cert), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, []byte(c.pkcs8(t)), 0o600); err != nil {
		t.Fatal(err)
	}

	form := sendWithCertificate(t, map[string]string{"MICROSOFT_GRAPH_CERTIFICATE": certPath, "MICROSOFT_GRAPH_PRIVATE_KEY": keyPath})

	verifyAssertion(t, c, form)
}

func TestAWrongPassphraseNeverAppearsInTheError(t *testing.T) {
	c := newCertificate(t)
	cfg := certificateConfig(c.cert, c.encrypted(t, "right passphrase"))
	cfg.KeyPassphrase = "wrong passphrase"

	_, err := msgraphmail.NewClient(cfg)

	if !errors.Is(err, msgraphmail.ErrInvalidCredentials) || strings.Contains(err.Error(), "wrong passphrase") {
		t.Fatalf("got %v, want ErrInvalidCredentials without the passphrase", err)
	}
}

func TestAnEncryptedKeyNeedsItsPassphrase(t *testing.T) {
	c := newCertificate(t)

	_, err := msgraphmail.NewClient(certificateConfig(c.cert, c.encrypted(t, "secret")))

	if !errors.Is(err, msgraphmail.ErrInvalidCredentials) || !strings.Contains(err.Error(), "MICROSOFT_GRAPH_KEY_PASSPHRASE") {
		t.Fatalf("got %v, want a hint to set the passphrase", err)
	}
}

func TestNeverFetchesCertificatesFromURLs(t *testing.T) {
	c := newCertificate(t)

	_, err := msgraphmail.NewClient(certificateConfig("https://example.test/cert.pem", c.pkcs8(t)))

	if !errors.Is(err, msgraphmail.ErrInvalidCredentials) || !strings.Contains(err.Error(), "not a URL") {
		t.Fatalf("got %v, want URLs refused", err)
	}
}

func TestAnInvalidKeyNeverAppearsInTheError(t *testing.T) {
	c := newCertificate(t)
	key := "-----BEGIN PRIVATE KEY-----\nc2VjcmV0LWtleS1tYXRlcmlhbA==\n-----END PRIVATE KEY-----\n"

	_, err := msgraphmail.NewClient(certificateConfig(c.cert, key))

	if !errors.Is(err, msgraphmail.ErrInvalidCredentials) || strings.Contains(err.Error(), "c2VjcmV0") {
		t.Fatalf("got %v, want ErrInvalidCredentials without the key", err)
	}
}

func TestRefusesKeysThatArentRSA(t *testing.T) {
	c := newCertificate(t)
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(ecKey)
	if err != nil {
		t.Fatal(err)
	}

	_, err = msgraphmail.NewClient(certificateConfig(c.cert, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))))

	if !errors.Is(err, msgraphmail.ErrInvalidCredentials) || !strings.Contains(err.Error(), "RSA") {
		t.Fatalf("got %v, want RSA keys only", err)
	}
}

func TestRequiresTheIDsAndCredentials(t *testing.T) {
	c := newCertificate(t)
	tests := map[string]struct {
		cfg  msgraphmail.Config
		want error
	}{
		"tenant":      {msgraphmail.Config{ClientID: "client-id", ClientSecret: "secret"}, msgraphmail.ErrMissingTenantID},
		"client":      {msgraphmail.Config{TenantID: "tenant-id", ClientSecret: "secret"}, msgraphmail.ErrMissingClientID},
		"credentials": {msgraphmail.Config{TenantID: "tenant-id", ClientID: "client-id"}, msgraphmail.ErrMissingCredentials},
		"private key": {certificateConfig(c.cert, ""), msgraphmail.ErrMissingPrivateKey},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := msgraphmail.NewClient(test.cfg); !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
		})
	}
}
