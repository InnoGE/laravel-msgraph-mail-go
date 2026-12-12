package msgraphmail_test

import (
	"encoding/json"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	msgraphmail "github.com/InnoGE/laravel-msgraph-mail-go"
)

const (
	tokenURL = "https://login.microsoftonline.com/tenant-id/oauth2/v2.0/token"
	sendURL  = "https://graph.microsoft.com/v1.0/users/sender%40example.test/sendMail"
)

// newApp builds an application with the package installed, configured for a
// client secret and sending as sender@example.test.
func newApp(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	return newAppWith(t, msgraphmail.New(), with...)
}

func newAppWith(t testing.TB, pkg *msgraphmail.Package, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	with = append([]laraveltest.Option{laraveltest.Env(map[string]string{
		"MAIL_MAILER":                   "microsoft-graph",
		"MAIL_FROM_ADDRESS":             "sender@example.test",
		"MAIL_FROM_NAME":                "Laravel",
		"MICROSOFT_GRAPH_TENANT_ID":     "tenant-id",
		"MICROSOFT_GRAPH_CLIENT_ID":     "client-id",
		"MICROSOFT_GRAPH_CLIENT_SECRET": "client-secret",
	})}, with...)

	return laraveltest.New(t, laravel.Options{Packages: []laravel.Package{pkg}}, with...)
}

// fake answers the token endpoint and fails every request no pattern matches.
func fake(client *laraveltest.Client) *httpclienttest.Fake {
	return httpclienttest.New(client).
		Respond(tokenURL, httpclienttest.JSON(map[string]any{"access_token": "graph-token", "expires_in": 3600})).
		PreventStrayRequests()
}

// body decodes a request's JSON body, or returns an empty map for a request
// without one, like the token request.
func body(t testing.TB, req *httpclienttest.Request) map[string]any {
	t.Helper()
	decoded := map[string]any{}
	_ = json.Unmarshal(req.Body, &decoded)

	return decoded
}

// message returns the message in a sendMail request's body.
func message(t testing.TB, req *httpclienttest.Request) map[string]any {
	t.Helper()
	m, _ := body(t, req)["message"].(map[string]any)
	if m == nil {
		m = map[string]any{}
	}

	return m
}

// equalJSON reports whether got encodes like want.
func equalJSON(got, want any) bool {
	a, errA := json.Marshal(got)
	b, errB := json.Marshal(want)

	return errA == nil && errB == nil && string(a) == string(b)
}

func isTokenRequest(req *httpclienttest.Request) bool {
	return req.URL == tokenURL
}

func sentTo(fake *httpclienttest.Fake, url string) []*httpclienttest.Request {
	var sent []*httpclienttest.Request
	for _, req := range fake.Sent() {
		if req.URL == url {
			sent = append(sent, req)
		}
	}

	return sent
}
