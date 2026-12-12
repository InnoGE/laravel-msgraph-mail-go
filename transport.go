package msgraphmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/httpclient"
	"go.laravel.com/mail"
)

const (
	// simpleSendLimit keeps a sendMail request below Microsoft Graph's limit
	// of about 4 MB.
	simpleSendLimit = 3_000_000
	// largeAttachmentSize is the size above which an attachment goes through
	// an upload session instead of a single request.
	largeAttachmentSize = 3_000_000
	// uploadChunkSize is a multiple of 320 KiB, as upload sessions require.
	uploadChunkSize = 3_276_800
)

// SaveToSentItems keeps or drops one email's copy in "Sent Items",
// overriding the mailer's setting. List it in a message's Options:
//
//	mail.Message{Subject: "Your invoice", Options: []mail.TransportOption{msgraphmail.SaveToSentItems(true)}}
type SaveToSentItems bool

// TransportOption names the option.
func (SaveToSentItems) TransportOption() string { return "microsoft-graph.save_to_sent_items" }

// Transport sends email through the Microsoft Graph API as the mailbox in
// the email's From address.
type Transport struct {
	client          *Client
	saveToSentItems bool
}

// NewTransport returns a transport for the Entra app in cfg without
// contacting Microsoft, for a mailer of your own:
//
//	transport, err := msgraphmail.NewTransport(cfg)
//	app.Mailer("archive", transport)
func NewTransport(cfg Config) (*Transport, error) {
	client, err := NewClient(cfg)
	if err != nil {
		return nil, err
	}

	return &Transport{client: client, saveToSentItems: cfg.SaveToSentItems}, nil
}

type attachment struct {
	name, contentType, contentID string
	data                         []byte
}

// fields are the attachment's properties that a file attachment and an upload
// session share.
func (a attachment) fields() map[string]any {
	fields := map[string]any{"name": a.name, "contentType": a.contentType, "isInline": a.contentID != ""}
	if a.contentID != "" {
		fields["contentId"] = a.contentID
	}

	return fields
}

func (a attachment) file() map[string]any {
	file := a.fields()
	file["@odata.type"] = "#microsoft.graph.fileAttachment"
	file["contentBytes"] = base64.StdEncoding.EncodeToString(a.data)

	return file
}

// Send delivers email. Mail above Microsoft Graph's sendMail limit goes
// through a draft and upload sessions, which need Mail.ReadWrite.
func (t *Transport) Send(ctx context.Context, email *mail.Email) error {
	save, ok, err := email.Option[SaveToSentItems]()
	if err != nil {
		return err
	}
	if !ok {
		save = SaveToSentItems(t.saveToSentItems)
	}

	attachments := make([]attachment, 0, len(email.Attachments))
	for _, a := range email.Attachments {
		data, err := a.Read(ctx)
		if err != nil {
			return err
		}
		attachments = append(attachments, attachment{name: a.Name(), contentType: a.ContentType(), contentID: a.ContentID(), data: data})
	}

	message := graphMessage(email)
	mailbox := t.client.HTTP().URLParameters("user", email.From.Email)

	// Estimates the request's size without base64-encoding every attachment twice.
	encoded, err := json.Marshal(message)
	if err != nil {
		return err
	}
	estimated := len(encoded)
	for _, a := range attachments {
		estimated += (len(a.data)+2)/3*4 + 200
	}
	if estimated > simpleSendLimit {
		return sendViaDraft(ctx, mailbox, message, attachments, bool(save))
	}

	files := make([]map[string]any, 0, len(attachments))
	for _, a := range attachments {
		files = append(files, a.file())
	}
	message["attachments"] = files
	_, err = mailbox.JSON(map[string]any{"message": message, "saveToSentItems": bool(save)}).
		Post(ctx, "/users/{user}/sendMail")

	return failed("sending the email", err)
}

// graphMessage returns email as a Microsoft Graph message without its attachments.
func graphMessage(email *mail.Email) map[string]any {
	body := map[string]any{"contentType": "Text", "content": email.Text}
	if email.HTML != "" {
		body = map[string]any{"contentType": "HTML", "content": email.HTML}
	}
	message := map[string]any{
		"subject":       email.Subject,
		"body":          body,
		"from":          address(email.From),
		"toRecipients":  addresses(email.To),
		"ccRecipients":  addresses(email.CC),
		"bccRecipients": addresses(email.BCC),
		"replyTo":       addresses(email.ReplyTo),
	}
	// Graph accepts only custom X- headers.
	var headers []map[string]string
	for _, name := range slices.Sorted(maps.Keys(email.Headers)) {
		if len(name) > 2 && strings.EqualFold(name[:2], "x-") {
			headers = append(headers, map[string]string{"name": name, "value": email.Headers[name]})
		}
	}
	if len(headers) > 0 {
		message["internetMessageHeaders"] = headers
	}

	return message
}

func sendViaDraft(ctx context.Context, mailbox *httpclient.Client, message map[string]any, attachments []attachment, save bool) error {
	draft, err := mailbox.JSON(message).PostJSON[struct {
		ID                string `json:"id"`
		InternetMessageID string `json:"internetMessageId"`
	}](ctx, "/users/{user}/messages")
	if status, ok := errors.AsType[*httpclient.StatusError](err); ok && status.Response.Status == http.StatusForbidden {
		return fmt.Errorf("%w: %w", ErrMissingMailReadWritePermission, err)
	}
	if err != nil {
		return failed("creating the draft", err)
	}
	if draft.ID == "" {
		return fmt.Errorf("msgraphmail: Microsoft Graph's draft has no id")
	}

	if !save && draft.InternetMessageID == "" {
		err = fmt.Errorf("msgraphmail: Microsoft Graph's draft has no internetMessageId to find its Sent Items copy by")
	} else {
		err = completeDraft(ctx, mailbox.URLParameters("id", draft.ID), attachments)
	}
	if err != nil {
		// The cleanup must outlive a cancelled send, or the draft and its attachments stay behind.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		deleteQuietly(cleanup, mailbox, draft.ID)
		return err
	}
	if !save {
		removeFromSentItems(ctx, mailbox, draft.InternetMessageID)
	}

	return nil
}

func completeDraft(ctx context.Context, draft *httpclient.Client, attachments []attachment) error {
	for _, a := range attachments {
		if len(a.data) > largeAttachmentSize {
			if err := upload(ctx, draft, a); err != nil {
				return err
			}
			continue
		}
		_, err := draft.JSON(a.file()).Post(ctx, "/users/{user}/messages/{id}/attachments")
		if err != nil {
			return failed("adding an attachment", err)
		}
	}
	_, err := draft.Post(ctx, "/users/{user}/messages/{id}/send")

	return failed("sending the draft", err)
}

func upload(ctx context.Context, draft *httpclient.Client, a attachment) error {
	item := a.fields()
	item["attachmentType"] = "file"
	item["size"] = len(a.data)
	session, err := draft.JSON(map[string]any{"AttachmentItem": item}).PostJSON[struct {
		UploadURL string `json:"uploadUrl"`
	}](ctx, "/users/{user}/messages/{id}/attachments/createUploadSession")
	if err != nil {
		return failed("creating an upload session", err)
	}
	if session.UploadURL == "" {
		return fmt.Errorf("msgraphmail: Microsoft Graph's upload session has no uploadUrl")
	}

	// The upload URL carries its own authorization, so the access token isn't sent.
	total := len(a.data)
	for start := 0; start < total; start += uploadChunkSize {
		end := min(start+uploadChunkSize, total)
		_, err := unauthenticated.Header("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end-1, total)).
			Body(a.data[start:end], "application/octet-stream").
			Put(ctx, session.UploadURL)
		if err != nil {
			return failed("uploading an attachment", err)
		}
	}

	return nil
}

// removeFromSentItems deletes the sent draft's copy, which Microsoft always
// keeps in "Sent Items", once it shows up there.
//
// ponytail: polls inline, so a large send can take up to 8s longer; a delayed
// queued job if that ever blocks a request too long.
func removeFromSentItems(ctx context.Context, mailbox *httpclient.Client, internetMessageID string) {
	filter := "internetMessageId eq '" + strings.ReplaceAll(internetMessageID, "'", "''") + "'"
	for attempt := range 5 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
		// Only Sent Items: a copy the sender also received has the same internetMessageId.
		found, err := mailbox.QueryParam("$filter", filter).QueryParam("$select", "id").GetJSON[struct {
			Value []struct {
				ID string `json:"id"`
			} `json:"value"`
		}](ctx, "/users/{user}/mailFolders/sentitems/messages")
		switch {
		case err != nil:
			slog.WarnContext(ctx, "msgraphmail: couldn't look up the sent message to delete it from Sent Items", "internet_message_id", internetMessageID, "error", err)
			return
		case len(found.Value) > 0:
			deleteQuietly(ctx, mailbox, found.Value[0].ID)
			return
		}
	}
	slog.WarnContext(ctx, "msgraphmail: the sent message didn't appear in time, so it stays in Sent Items", "internet_message_id", internetMessageID)
}

func deleteQuietly(ctx context.Context, mailbox *httpclient.Client, id string) {
	_, err := mailbox.URLParameters("id", id).Post(ctx, "/users/{user}/messages/{id}/permanentDelete")
	if err != nil {
		slog.WarnContext(ctx, "msgraphmail: couldn't delete the Microsoft Graph message", "message_id", id, "error", err)
	}
}

// failed names the step that failed and keeps the HTTP error in the chain, so
// a queued email that Graph rejects fails for good while outages are retried.
func failed(action string, err error) error {
	if err == nil {
		return nil
	}

	return fmt.Errorf("msgraphmail: Microsoft Graph failed %s: %w", action, err)
}

func address(a mail.Address) map[string]any {
	emailAddress := map[string]string{"address": a.Email}
	if a.Name != "" {
		emailAddress["name"] = a.Name
	}

	return map[string]any{"emailAddress": emailAddress}
}

func addresses(list []mail.Address) []map[string]any {
	out := make([]map[string]any, 0, len(list))
	for _, a := range list {
		out = append(out, address(a))
	}

	return out
}
