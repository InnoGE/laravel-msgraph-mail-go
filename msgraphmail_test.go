package msgraphmail_test

import (
	"errors"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"

	msgraphmail "github.com/InnoGE/laravel-msgraph-mail-go"
)

func TestConfigureCallbacksRunAfterTheEnvironment(t *testing.T) {
	client := newAppWith(t, msgraphmail.New(func(cfg *msgraphmail.Config) { cfg.ClientSecret = "from-code" }))
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	if err := send(t, client, mail.Message{Text: "Hi"}); err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		return isTokenRequest(req) && req.Data()["client_secret"] == "from-code"
	})
}

func TestInvalidSettingsStopTheAppWhenGraphIsTheDefaultMailer(t *testing.T) {
	cfg := laraveltest.Config()
	cfg.Mail.Mailer = msgraphmail.Mailer

	_, err := laravel.New(laravel.Options{Config: cfg, Env: config.NewEnv(nil), Packages: []laravel.Package{msgraphmail.New()}})

	if !errors.Is(err, msgraphmail.ErrMissingTenantID) {
		t.Fatalf("got %v, want the app to refuse to start", err)
	}
}

func TestInvalidSettingsStopTheAppWhenTheFailoverMailerUsesGraph(t *testing.T) {
	cfg := laraveltest.Config()
	cfg.Mail.Mailer = "failover"
	cfg.Mail.Failover = []string{msgraphmail.Mailer, "log"}

	_, err := laravel.New(laravel.Options{Config: cfg, Env: config.NewEnv(nil), Packages: []laravel.Package{msgraphmail.New()}})

	if !errors.Is(err, msgraphmail.ErrMissingTenantID) {
		t.Fatalf("got %v, want the app to refuse to start", err)
	}
}

func TestInvalidSettingsFailTheFirstSendOtherwise(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"MAIL_MAILER": "log", "MICROSOFT_GRAPH_CLIENT_ID": ""}))
	graph := fake(client)

	err := mail.Use(msgraphmail.Mailer).To(mail.Addr("reader@example.test")).Send(client.Context(), mail.Message{Text: "Hi"})

	if !errors.Is(err, msgraphmail.ErrMissingClientID) {
		t.Fatalf("got %v, want ErrMissingClientID", err)
	}
	graph.AssertNothingSent()
}

func TestATransportServesAMailerOfYourOwn(t *testing.T) {
	client := newApp(t, laraveltest.OptionFunc(func(t testing.TB, options *laravel.Options) {
		options.Register = func(app *laravel.Registrar) error {
			cfg := msgraphmail.ConfigFromEnv(app.Env())
			cfg.SaveToSentItems = true
			transport, err := msgraphmail.NewTransport(cfg)
			if err != nil {
				return err
			}
			app.Mailer("archive", transport)

			return nil
		}
	}))
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	err := mail.Use("archive").To(mail.Addr("reader@example.test")).Send(client.Context(), mail.Message{Text: "Hi"})
	if err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == sendURL && req.Data()["saveToSentItems"] == true
	})
}

func TestTheCommandSendsATestMail(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond("https://graph.microsoft.com/v1.0/users/*/sendMail", httpclienttest.Status(202))

	client.Command("msgraph-mail:send-test --to reader@example.test --from other@example.test").
		AssertSuccessful().
		AssertErrorOutputContains("A test mail has been sent, please check if it arrived at reader@example.test.")

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		m := message(req)
		return req.URL == "https://graph.microsoft.com/v1.0/users/other%40example.test/sendMail" &&
			m["subject"] == "This is a test mail from Microsoft Graph" &&
			equalJSON(m["toRecipients"], []any{map[string]any{"emailAddress": map[string]any{"address": "reader@example.test"}}})
	})
}

func TestTheCommandAsksForTheRecipient(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	client.Command("msgraph-mail:send-test", laraveltest.Answer("To which email address should we send a test?", "asked@example.test")).
		AssertSuccessful()

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		return equalJSON(message(req)["toRecipients"], []any{map[string]any{"emailAddress": map[string]any{"address": "asked@example.test"}}})
	})
}

func TestTheCommandSendsThroughTheMailerItNames(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"MAIL_MAILER": "log"}))
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	client.Command("msgraph-mail:send-test --to reader@example.test --mailer microsoft-graph").AssertSuccessful()

	graph.AssertSent(func(req *httpclienttest.Request) bool { return req.URL == sendURL })
}
