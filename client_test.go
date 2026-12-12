package msgraphmail_test

import (
	"errors"
	"strings"
	"testing"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	msgraphmail "github.com/InnoGE/laravel-msgraph-mail-go"
)

func TestTheClientSendsTheTokenToGraph(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond("https://graph.microsoft.com/v1.0/users/*", httpclienttest.JSON(map[string]any{"value": []any{}}))
	ctx := client.Context()

	http, err := msgraphmail.From(ctx).HTTP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := http.URLParameters("user", "support@example.test").Get(ctx, "/users/{user}/messages"); err != nil {
		t.Fatal(err)
	}
	next := "https://graph.microsoft.com/v1.0/users/support%40example.test/messages?$skip=10"
	if _, err := http.Get(ctx, next); err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == "https://graph.microsoft.com/v1.0/users/support%40example.test/messages" &&
			req.HasHeader("Authorization", "Bearer graph-token")
	})
	graph.AssertSent(func(req *httpclienttest.Request) bool { return strings.HasSuffix(req.URL, "?$skip=10") })
}

func TestTheClientNeverSendsTheTokenElsewhere(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond("*", httpclienttest.Status(200))
	ctx := client.Context()

	http, err := msgraphmail.From(ctx).HTTP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, url := range []string{
		"https://example.test/v1.0/users",
		"https://graph.microsoft.com.example.test/v1.0/users",
		"https://graph.microsoft.com/beta/users",
		"http://graph.microsoft.com/v1.0/users",
	} {
		if _, err := http.Get(ctx, url); !errors.Is(err, msgraphmail.ErrUntrustedURL) {
			t.Errorf("got %v for %s, want ErrUntrustedURL", err, url)
		}
	}

	graph.AssertNotSent(func(req *httpclienttest.Request) bool { return !isTokenRequest(req) })
}

func TestPathSegmentsCantLeaveTheirSegment(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond("https://graph.microsoft.com/v1.0/*", httpclienttest.Status(200))
	ctx := client.Context()

	http, err := msgraphmail.From(ctx).HTTP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := http.URLParameters("user", "a/../../me").Get(ctx, "/users/{user}/messages"); err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == "https://graph.microsoft.com/v1.0/users/a%2F..%2F..%2Fme/messages"
	})
}

func TestAnUnusedClientReportsItsConfigurationOnUse(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"MAIL_MAILER": "log", "MICROSOFT_GRAPH_TENANT_ID": ""}))
	ctx := client.Context()

	_, err := msgraphmail.From(ctx).HTTP(ctx)

	if !errors.Is(err, msgraphmail.ErrMissingTenantID) {
		t.Fatalf("got %v, want ErrMissingTenantID", err)
	}
}
