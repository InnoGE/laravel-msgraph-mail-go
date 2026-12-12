package msgraphmail_test

import (
	"encoding/json"
	"slices"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"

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

// send sends message to reader@example.test through the default mailer.
func send(t testing.TB, client *laraveltest.Client, message mail.Message) error {
	t.Helper()

	return mail.To(mail.Addr("reader@example.test")).Send(client.Context(), message)
}

// fake answers the token endpoint and fails every request no pattern matches.
func fake(client *laraveltest.Client) *httpclienttest.Fake {
	return httpclienttest.New(client).
		Respond(tokenURL, httpclienttest.JSON(map[string]any{"access_token": "graph-token", "expires_in": 3600})).
		PreventStrayRequests()
}

// message returns the message in a sendMail request's body.
func message(req *httpclienttest.Request) map[string]any {
	m, _ := req.Data()["message"].(map[string]any)

	return m
}

// permanent mirrors the framework's rule for failing a queued email for good
// (go.laravel.com deliveries.go): a Permanent method found through single
// Unwraps, and every error of a join permanent.
func permanent(err error) bool {
	switch err := err.(type) {
	case interface{ Permanent() bool }:
		return err.Permanent()
	case interface{ Unwrap() error }:
		return permanent(err.Unwrap())
	case interface{ Unwrap() []error }:
		errs := err.Unwrap()
		return len(errs) > 0 && !slices.ContainsFunc(errs, func(err error) bool { return !permanent(err) })
	}

	return false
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
