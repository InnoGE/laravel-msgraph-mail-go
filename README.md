# Laravel Microsoft Graph Mail for Laravel Go

[![CI](https://github.com/InnoGE/laravel-msgraph-mail-go/actions/workflows/ci.yml/badge.svg)](https://github.com/InnoGE/laravel-msgraph-mail-go/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/InnoGE/laravel-msgraph-mail-go.svg)](https://pkg.go.dev/github.com/InnoGE/laravel-msgraph-mail-go)

- [Introduction](#introduction)
- [Installation](#installation)
    - [Framework Versions](#framework-versions)
    - [Registering the Entra App](#registering-the-entra-app)
    - [Configuring the Mailer](#configuring-the-mailer)
    - [Certificate Authentication](#certificate-authentication)
- [Sending Mail](#sending-mail)
    - [Saving Mail to Sent Items](#saving-mail-to-sent-items)
    - [Large Attachments](#large-attachments)
    - [Sending a Test Mail](#sending-a-test-mail)
- [Using the Graph Client](#using-the-graph-client)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Microsoft 365 is retiring basic authentication for SMTP, and sending through a shared Exchange mailbox with a password
was never a great idea anyway. This package gives [Laravel Go](https://github.com/laravel/go) a `microsoft-graph` mail
transport that sends your mail through the Microsoft Graph API instead, authenticated as an Entra app with a client
secret or a certificate.

It is the Go port of [innoge/laravel-msgraph-mail](https://github.com/InnoGE/laravel-msgraph-mail). Your mailables,
notifications and `mail.To(...)` calls stay exactly as they are. You only switch the mailer:

```ini
MAIL_MAILER=microsoft-graph
```

Large attachments are sent through Microsoft Graph upload sessions automatically, so a 20 MB PDF works just like a
two-line password reset.

<a name="installation"></a>
## Installation

The package requires Go 1.27+ and Laravel Go v0.3.0:

```shell
go get github.com/InnoGE/laravel-msgraph-mail-go
```

Then install the package in your application's `bootstrap/app.go`:

```go
import (
    msgraphmail "github.com/InnoGE/laravel-msgraph-mail-go"
    laravel "go.laravel.com"
)

func Options() laravel.Options {
    return laravel.Options{
        Packages: []laravel.Package{msgraphmail.New()},
        // ...
    }
}
```

<a name="framework-versions"></a>
### Framework Versions

This is the Laravel Go package. For Laravel on PHP, use [innoge/laravel-msgraph-mail](https://github.com/InnoGE/laravel-msgraph-mail), and for Laravel Rust [innoge-laravel-msgraph-mail](https://github.com/InnoGE/laravel-msgraph-mail-rust). Pick the package and version for your framework:

| Framework | Package | Version |
|---|---|---|
| Laravel 12, 13 (PHP 8.3+) | [`innoge/laravel-msgraph-mail`](https://github.com/InnoGE/laravel-msgraph-mail) | 3.x |
| Laravel 11 to 13 (PHP 8.2+) | [`innoge/laravel-msgraph-mail`](https://github.com/InnoGE/laravel-msgraph-mail) | 2.x |
| Laravel 9.38 to 13 (PHP 8.1+) | [`innoge/laravel-msgraph-mail`](https://github.com/InnoGE/laravel-msgraph-mail) | 1.x |
| [Laravel Rust](https://laravel.com/rust) 0.1.4 to 0.3 (Rust 1.99+) | [`innoge-laravel-msgraph-mail`](https://github.com/InnoGE/laravel-msgraph-mail-rust) | 1.x |
| [Laravel Go](https://github.com/laravel/go) 0.3 (Go 1.27+) | [`github.com/InnoGE/laravel-msgraph-mail-go`](https://github.com/InnoGE/laravel-msgraph-mail-go) | 0.1.x |

<a name="registering-the-entra-app"></a>
### Registering the Entra App

The transport authenticates as a Microsoft Entra app with an application permission:

1. In the [Entra admin center](https://entra.microsoft.com), go to **App registrations** and create a new
   registration. Note the **Application (client) ID** and the **Directory (tenant) ID**.
2. Under **Certificates & secrets**, create a client secret, or upload a certificate if you'd rather not rotate
   secrets (see [Certificate Authentication](#certificate-authentication)).
3. Under **API permissions**, add the Microsoft Graph **application** permission `Mail.Send` and grant admin consent.
   If you send [large attachments](#large-attachments), add `Mail.ReadWrite` as well.
4. Limit the app to the mailboxes it may send from. An application permission covers every mailbox in your tenant by
   default, so restrict it with [RBAC for Applications](https://learn.microsoft.com/exchange/permissions-exo/application-rbac)
   or an Application Access Policy.

<a name="configuring-the-mailer"></a>
### Configuring the Mailer

The package reads its settings from the environment and registers a `microsoft-graph` mailer that uses them. Add your
credentials to the `.env` file and switch the default mailer:

```ini
MAIL_MAILER=microsoft-graph
MAIL_FROM_ADDRESS=noreply@example.com

MICROSOFT_GRAPH_TENANT_ID=
MICROSOFT_GRAPH_CLIENT_ID=
MICROSOFT_GRAPH_CLIENT_SECRET=

# Optional. Keep sent mail in the sender's "Sent Items" folder. Defaults to false.
MAIL_SAVE_TO_SENT_ITEMS=false
```

Mail is sent from the mailbox in the email's `From` address, which defaults to `MAIL_FROM_ADDRESS`. It must be the
primary SMTP address of a real mailbox in your tenant.

Nothing contacts Microsoft while the application starts. When `microsoft-graph` is your default mailer, or one your
default failover mailer tries, a missing ID or an unreadable certificate stops the application from starting, so you
catch it at deploy time. Otherwise the mailer's first send fails with the same error.

To configure the package in code instead, pass a function to `New`. It runs after the package read the environment:

```go
msgraphmail.New(func(cfg *msgraphmail.Config) {
    cfg.ClientSecret = secrets.Get("graph-client-secret")
})
```

For a further mailer, such as one for another app registration or one that keeps its mail in "Sent Items", create a
transport and register it in your options' `Register` function:

```go
Register: func(app *laravel.Registrar) error {
    cfg := msgraphmail.ConfigFromEnv(app.Env())
    cfg.SaveToSentItems = true
    archive, err := msgraphmail.NewTransport(cfg)
    if err != nil {
        return err
    }
    app.Mailer("archive", archive)

    return nil
},
```

<a name="certificate-authentication"></a>
### Certificate Authentication

Client secrets expire, and an expired secret means mail silently stops going out. Certificates are the more robust
choice. Upload the certificate to your app registration under **Certificates & secrets**, then set:

```ini
# PEM content or a local file path for each.
MICROSOFT_GRAPH_CERTIFICATE=/etc/secrets/graph-certificate.pem
MICROSOFT_GRAPH_PRIVATE_KEY=/etc/secrets/graph-private-key.pem
# Only needed for an encrypted private key.
MICROSOFT_GRAPH_KEY_PASSPHRASE=
```

A certificate takes precedence over a client secret. The private key may be a PKCS#8 key (`BEGIN PRIVATE KEY`), an
encrypted PKCS#8 key (`BEGIN ENCRYPTED PRIVATE KEY`) or an RSA key (`BEGIN RSA PRIVATE KEY`). File paths must point to
local files, URLs are never fetched, and no error message ever contains your key or passphrase.

<a name="sending-mail"></a>
## Sending Mail

There's nothing new to learn. Once the mailer is configured, send mail the way you always do:

```go
err := mail.To(customer).Send(r, mails.OrderShipped{Order: order})

// Or, when microsoft-graph isn't your default mailer:
err := mail.Use("microsoft-graph").To(customer).Send(r, mails.OrderShipped{Order: order})
```

HTML and text bodies, Cc, Bcc, Reply-To, display names, attachments and inline images are all supported. Custom headers
whose names start with `X-` are sent as internet message headers. Microsoft Graph accepts no others, so the transport
drops them, along with tags.

Microsoft Graph accepts a mail without returning a message ID, and a rejected mail fails the send with the Graph error
in its chain. Queued mail that Graph rejects with a 4xx status fails without retrying, while outages are retried.

<a name="saving-mail-to-sent-items"></a>
### Saving Mail to Sent Items

By default, sent mail isn't kept in the sender's "Sent Items" folder. You may change the default with
`MAIL_SAVE_TO_SENT_ITEMS`, or decide per message with the `SaveToSentItems` option. The option is kept when the mail is
queued:

```go
mail.Message{
    Subject: "Your invoice",
    View:    "mails.invoice",
    Options: []mail.TransportOption{msgraphmail.SaveToSentItems(true)},
}
```

<a name="large-attachments"></a>
### Large Attachments

Microsoft Graph rejects `sendMail` requests larger than about 4 MB. When your mail is bigger, the transport creates a
draft, uploads the attachments in chunks through [upload sessions](https://learn.microsoft.com/graph/outlook-large-attachments)
and then sends the draft. You don't have to do anything, but this path needs the `Mail.ReadWrite` application
permission. Without it, the send fails with `msgraphmail.ErrMissingMailReadWritePermission`, which tells you exactly
that.

Microsoft always keeps a sent draft in "Sent Items". When saving to Sent Items is disabled, the transport removes it
again afterwards, and a failed send deletes its draft. Laravel Go limits an email's attachments to 25 MiB in total.

<a name="sending-a-test-mail"></a>
### Sending a Test Mail

The package registers a console command that sends a short test mail through a Microsoft Graph mailer:

```shell
go run . msgraph-mail:send-test --to you@example.com
```

`--mailer` picks the mailer (the default mailer otherwise) and `--from` the sender mailbox. Without `--to`, the command
asks for the recipient.

<a name="using-the-graph-client"></a>
## Using the Graph Client

The authenticated client behind the transport is available for your own Microsoft Graph calls. It caches its access
token, renews it as requests go out, and only ever sends it to the Microsoft Graph API. Fill path segments with `URLParameters` so they are
encoded:

```go
messages, err := msgraphmail.From(r).HTTP().URLParameters("user", "support@example.com").
    GetJSON[MessageList](r, "/users/{user}/messages")
```

`HTTP` returns a Laravel Go [HTTP client](https://github.com/laravel/go-framework/blob/0.x/docs/http-client.md) for
`https://graph.microsoft.com/v1.0` that returns a `*httpclient.StatusError` for every non-2xx response. Absolute Graph
URLs, such as an `@odata.nextLink`, work too, and every other URL fails with `msgraphmail.ErrUntrustedURL`. Create a
client for another app registration with `msgraphmail.NewClient(cfg)`.

<a name="testing"></a>
## Testing

Laravel Go's `mailtest.New` works as usual. To test the transport itself, fake the HTTP client. No Microsoft account is
needed:

```go
graph := httpclienttest.New(client).
    Respond("login.microsoftonline.com/*", httpclienttest.JSON(map[string]any{"access_token": "token", "expires_in": 3600})).
    Respond("graph.microsoft.com/v1.0/users/*/sendMail", httpclienttest.Status(202)).
    PreventStrayRequests()
```

To work on the package itself, see [CONTRIBUTING](CONTRIBUTING.md) for the checks every change must pass.

## Changelog

Please see the [CHANGELOG](CHANGELOG.md) for what has changed recently.

## Contributing

Please see [CONTRIBUTING](CONTRIBUTING.md) for details.

## Security Vulnerabilities

Please review [our security policy](SECURITY.md) on how to report security vulnerabilities.

## Credits

- [Tim Geisendoerfer](https://github.com/InnoGE)
- [All Contributors](https://github.com/InnoGE/laravel-msgraph-mail-go/graphs/contributors)

## License

The MIT License (MIT). Please see the [License File](LICENSE.md) for more information.
