package msgraphmail

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/httpclient"
)

// BaseURL is the Microsoft Graph API that the access token is sent to.
const BaseURL = "https://graph.microsoft.com/v1.0"

// unauthenticated sends with the application's HTTP client, so tests fake it, but never
// follows a redirect, which could take a request elsewhere.
var unauthenticated = httpclient.CheckRedirect(func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}).EnsureSuccessful()

// Client is an authenticated Microsoft Graph API client. It caches its access
// token and is safe for concurrent use.
type Client struct {
	tenantID    string
	clientID    string
	credentials credentials
	// err is the invalid configuration a client registered by the package
	// reports on use.
	err error

	mu      sync.Mutex
	token   string
	expires time.Time
}

// NewClient returns a client for the Entra app in cfg without contacting
// Microsoft.
func NewClient(cfg Config) (*Client, error) {
	switch {
	case cfg.TenantID == "":
		return nil, ErrMissingTenantID
	case cfg.ClientID == "":
		return nil, ErrMissingClientID
	}
	credentials, err := newCredentials(cfg)
	if err != nil {
		return nil, err
	}

	return &Client{tenantID: cfg.TenantID, clientID: cfg.ClientID, credentials: credentials}, nil
}

// HTTP returns an HTTP client that sends the access token to Microsoft Graph,
// fetching or renewing it as each request goes out. Relative URLs resolve
// against [BaseURL], so fill path segments with URLParameters to have them
// encoded:
//
//	res, err := msgraphmail.From(ctx).HTTP().URLParameters("user", "support@example.com").
//		Get(ctx, "/users/{user}/messages")
//
// Absolute URLs within [BaseURL], such as an @odata.nextLink, work too. Every
// other URL fails with [ErrUntrustedURL]. Non-2xx responses return a
// [*httpclient.StatusError].
func (c *Client) HTTP() *httpclient.Client {
	return unauthenticated.BaseURL(BaseURL).BeforeSending(func(req *http.Request) error {
		u := req.URL
		if u.Scheme != "https" || u.Host != "graph.microsoft.com" || u.User != nil ||
			!strings.HasPrefix(u.Path, "/v1.0/") || leavesItsPath(u) {
			return ErrUntrustedURL
		}
		token, err := c.accessToken(req.Context())
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)

		return nil
	})
}

// leavesItsPath reports whether u has a ".." segment, which Graph would
// resolve out of /v1.0. An encoded slash keeps ".." inside its segment.
func leavesItsPath(u *url.URL) bool {
	for _, segment := range strings.Split(u.EscapedPath(), "/") {
		if s, _ := url.PathUnescape(segment); s == ".." {
			return true
		}
	}

	return false
}

// accessToken returns the cached access token, or requests a new one when it
// expires within a minute.
//
// ponytail: one token request at a time, and callers waiting on the lock ignore
// their ctx until it returns.
func (c *Client) accessToken(ctx context.Context) (string, error) {
	if c.err != nil {
		return "", c.err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	now := date.Now(ctx)
	if c.token != "" && now.Before(c.expires) {
		return c.token, nil
	}

	endpoint := "https://login.microsoftonline.com/" + url.PathEscape(c.tenantID) + "/oauth2/v2.0/token"
	form, err := c.credentials.form(c.clientID, endpoint, now)
	if err != nil {
		return "", err
	}
	body, err := unauthenticated.Form(form).PostJSON[struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}](ctx, endpoint)
	if err != nil {
		return "", fmt.Errorf("msgraphmail: couldn't get a Microsoft Graph access token: %w", err)
	}
	if body.AccessToken == "" {
		return "", fmt.Errorf("msgraphmail: Microsoft's token response has no access_token")
	}

	c.token = body.AccessToken
	c.expires = now.Add(time.Duration(max(body.ExpiresIn-60, 60)) * time.Second)

	return c.token, nil
}
