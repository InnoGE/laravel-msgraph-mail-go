// Package msgraphmail sends Laravel Go mail through the Microsoft Graph API.
//
// Install the package in bootstrap/app.go and select the mailer with
// MAIL_MAILER=microsoft-graph:
//
//	Packages: []laravel.Package{msgraphmail.New()},
package msgraphmail

import (
	"context"
	"slices"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

// Mailer is the name of the mailer the package registers.
const Mailer = "microsoft-graph"

// Config holds the Entra app's credentials and the mailer's defaults.
type Config struct {
	// TenantID is the Directory (tenant) ID. MICROSOFT_GRAPH_TENANT_ID sets it.
	TenantID string
	// ClientID is the Application (client) ID. MICROSOFT_GRAPH_CLIENT_ID sets it.
	ClientID string
	// ClientSecret authenticates the app unless a certificate is set.
	// MICROSOFT_GRAPH_CLIENT_SECRET sets it.
	ClientSecret string
	// Certificate is the PEM certificate, or the path of a local file holding
	// it. MICROSOFT_GRAPH_CERTIFICATE sets it.
	Certificate string
	// PrivateKey is the certificate's PEM private key, or the path of a local
	// file holding it. MICROSOFT_GRAPH_PRIVATE_KEY sets it.
	PrivateKey string
	// KeyPassphrase decrypts an encrypted private key.
	// MICROSOFT_GRAPH_KEY_PASSPHRASE sets it.
	KeyPassphrase string
	// SaveToSentItems keeps sent mail in the sender's "Sent Items" folder.
	// MAIL_SAVE_TO_SENT_ITEMS sets it, and it is off unless set.
	SaveToSentItems bool
}

// ConfigFromEnv reads the settings from env.
func ConfigFromEnv(env *config.Env) Config {
	return Config{
		TenantID:        env.String("MICROSOFT_GRAPH_TENANT_ID", ""),
		ClientID:        env.String("MICROSOFT_GRAPH_CLIENT_ID", ""),
		ClientSecret:    env.String("MICROSOFT_GRAPH_CLIENT_SECRET", ""),
		Certificate:     env.String("MICROSOFT_GRAPH_CERTIFICATE", ""),
		PrivateKey:      env.String("MICROSOFT_GRAPH_PRIVATE_KEY", ""),
		KeyPassphrase:   env.String("MICROSOFT_GRAPH_KEY_PASSPHRASE", ""),
		SaveToSentItems: env.Bool("MAIL_SAVE_TO_SENT_ITEMS", false),
	}
}

// Package adds the microsoft-graph mailer, the Graph [Client] service and the
// msgraph-mail:send-test command to an application.
type Package struct {
	configure []func(*Config)
}

// New returns the package. Each configure function changes the settings
// after the package read them from the environment.
func New(configure ...func(*Config)) *Package {
	return &Package{configure: configure}
}

// Register installs the package. When microsoft-graph is the default mailer,
// or one the default failover mailer tries, invalid settings stop the
// application from starting. Otherwise they fail the mailer's first send.
func (p *Package) Register(app *laravel.Registrar) error {
	cfg := ConfigFromEnv(app.Env())
	for _, change := range p.configure {
		change(&cfg)
	}

	client, err := NewClient(cfg)
	if err != nil {
		mail := app.Config().Mail
		if mail.Mailer == Mailer || mail.Mailer == "failover" && slices.Contains(mail.Failover, Mailer) {
			return err
		}
		client = &Client{err: err}
	}

	app.Services(client)
	app.Mailer(Mailer, &Transport{client: client, saveToSentItems: cfg.SaveToSentItems})
	app.Commands(&sendTestMail{})

	return nil
}

// From returns the Graph [Client] that ctx's application installed.
func From(ctx context.Context) *Client {
	return laravel.ServicesOf[*Client](ctx)
}

var _ laravel.Package = (*Package)(nil)
