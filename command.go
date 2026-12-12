package msgraphmail

import (
	"context"
	"flag"

	"go.laravel.com/console"
	"go.laravel.com/mail"
)

// SendTestMail is the msgraph-mail:send-test command, which sends a short test
// mail through a Microsoft Graph mailer.
type SendTestMail struct {
	from, to, mailer string
}

// Name returns the command's name.
func (*SendTestMail) Name() string { return "msgraph-mail:send-test" }

// Description returns the command's summary.
func (*SendTestMail) Description() string {
	return "Send a test email through a Microsoft Graph mailer"
}

// Flags declares the command's options.
func (s *SendTestMail) Flags(flags *flag.FlagSet) {
	flags.StringVar(&s.to, "to", "", "The `address` to send the test mail to")
	flags.StringVar(&s.from, "from", "", "The `mailbox` to send from, instead of MAIL_FROM_ADDRESS")
	flags.StringVar(&s.mailer, "mailer", "", "The `mailer` to send through, instead of the default mailer")
}

// Run sends the test mail, asking for the recipient when --to is missing.
func (s *SendTestMail) Run(ctx context.Context, c *console.Console) error {
	to := s.to
	if to == "" {
		var err error
		to, err = c.Ask(ctx, "To which email address should we send a test?", console.Required())
		if err != nil {
			return err
		}
	}

	mailer := mail.To(mail.Addr(to))
	if s.mailer != "" {
		mailer = mailer.Use(s.mailer)
	}
	message := mail.Message{
		Subject: "This is a test mail from Microsoft Graph",
		Text:    "This is a test mail sent through the Microsoft Graph API by innoge/laravel-msgraph-mail-go.",
	}
	if s.from != "" {
		message.From = mail.Addr(s.from)
	}

	c.Info("Sending test email...")
	if err := mailer.Send(ctx, message); err != nil {
		return err
	}
	c.Success("A test mail has been sent, please check if it arrived at " + to + ".")

	return nil
}
