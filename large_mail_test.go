package msgraphmail_test

import (
	"bytes"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/httpclient"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/mail"

	msgraphmail "github.com/InnoGE/laravel-msgraph-mail-go"
)

const (
	messagesURL  = "https://graph.microsoft.com/v1.0/users/sender%40example.test/messages"
	sentItemsURL = "https://graph.microsoft.com/v1.0/users/sender%40example.test/mailFolders/sentitems/messages"
	draftURL     = messagesURL + "/draft-id"
	uploadURL    = "https://outlook.office.com/api/v2.0/upload-session"
)

func largeMessage() mail.Message {
	return mail.Message{
		Subject: "Report",
		HTML:    "<p>Attached</p>",
		Headers: map[string]string{"X-Report": "monthly"},
		Attachments: []mail.Attachment{
			mail.AttachData(bytes.Repeat([]byte("a"), 3_500_000), "report.pdf"),
			mail.AttachData([]byte("small"), "notes.txt"),
		},
	}
}

func draftFake(fake *httpclienttest.Fake) *httpclienttest.Fake {
	return fake.
		Respond(draftURL+"/attachments/createUploadSession", httpclienttest.JSON(map[string]any{"uploadUrl": uploadURL})).
		Respond(uploadURL, httpclienttest.Status(200)).
		Respond(draftURL+"/*", httpclienttest.Status(202)).
		Respond(sentItemsURL+"?*", httpclienttest.JSON(map[string]any{"value": []any{map[string]any{"id": "sent-id"}}})).
		// What a mailbox-wide search would find first when the sender also received the mail.
		Respond(messagesURL+"?*", httpclienttest.JSON(map[string]any{"value": []any{map[string]any{"id": "inbox-copy"}}})).
		Respond(messagesURL+"/sent-id/permanentDelete", httpclienttest.Status(204)).
		Respond(messagesURL, httpclienttest.JSON(map[string]any{"id": "draft-id", "internetMessageId": "<abc@example.test>"}))
}

func TestSendsLargeMailThroughADraftAndAnUploadSession(t *testing.T) {
	client := newApp(t)
	graph := draftFake(fake(client))

	if err := send(t, client, largeMessage()); err != nil {
		t.Fatal(err)
	}

	drafts := sentTo(graph, messagesURL)
	if len(drafts) != 1 {
		t.Fatalf("got %d drafts, want 1", len(drafts))
	}
	draft := drafts[0].Data()
	if draft["subject"] != "Report" || !equalJSON(draft["internetMessageHeaders"], []any{map[string]any{"name": "X-Report", "value": "monthly"}}) {
		t.Fatalf("got draft %v", draft)
	}
	if _, ok := draft["attachments"]; ok {
		t.Fatal("the draft carries the attachments inline")
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		return strings.HasSuffix(req.URL, "/createUploadSession") && equalJSON(req.Data()["AttachmentItem"], map[string]any{
			"attachmentType": "file", "contentType": "application/pdf", "isInline": false, "name": "report.pdf", "size": 3_500_000,
		})
	})
	chunks := sentTo(graph, uploadURL)
	if len(chunks) != 2 {
		t.Fatalf("got %d chunks, want 2", len(chunks))
	}
	if got := chunks[0].Header.Get("Content-Range"); got != "bytes 0-3276799/3500000" {
		t.Errorf("got first Content-Range %q", got)
	}
	if got := chunks[1].Header.Get("Content-Range"); got != "bytes 3276800-3499999/3500000" {
		t.Errorf("got second Content-Range %q", got)
	}
	for _, chunk := range chunks {
		if chunk.Method != http.MethodPut || chunk.Header.Get("Authorization") != "" {
			t.Errorf("got a %s chunk with Authorization %q, want a PUT without the token", chunk.Method, chunk.Header.Get("Authorization"))
		}
	}
	if len(chunks[0].Body)+len(chunks[1].Body) != 3_500_000 {
		t.Error("the chunks don't add up to the attachment")
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == draftURL+"/attachments" && req.Data()["name"] == "notes.txt"
	})
	graph.AssertSent(func(req *httpclienttest.Request) bool { return req.URL == draftURL+"/send" })
	graph.AssertSent(func(req *httpclienttest.Request) bool {
		u, err := url.Parse(req.URL)
		return err == nil && req.Method == http.MethodGet &&
			strings.HasPrefix(req.URL, sentItemsURL+"?") &&
			u.Query().Get("$filter") == "internetMessageId eq '<abc@example.test>'"
	})
	graph.AssertSent(func(req *httpclienttest.Request) bool { return req.URL == messagesURL+"/sent-id/permanentDelete" })
	graph.AssertNotSent(func(req *httpclienttest.Request) bool {
		return strings.HasSuffix(req.URL, "sendMail") || strings.Contains(req.URL, "inbox-copy")
	})
}

func TestKeepsLargeMailInSentItemsWhenAsked(t *testing.T) {
	client := newApp(t)
	graph := draftFake(fake(client))

	message := largeMessage()
	message.Options = []mail.TransportOption{msgraphmail.SaveToSentItems(true)}
	if err := send(t, client, message); err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool { return req.URL == draftURL+"/send" })
	graph.AssertNotSent(func(req *httpclienttest.Request) bool {
		return req.Method == http.MethodGet || strings.HasSuffix(req.URL, "permanentDelete")
	})
}

func TestSendsLargeMailWhoseDraftHasNoInternetMessageID(t *testing.T) {
	client := newApp(t)
	graph := draftFake(fake(client).Respond(messagesURL, httpclienttest.JSON(map[string]any{"id": "draft-id"})))

	if err := send(t, client, largeMessage()); err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool { return req.URL == draftURL+"/send" })
	graph.AssertNotSent(func(req *httpclienttest.Request) bool {
		return req.Method == http.MethodGet || strings.HasSuffix(req.URL, "permanentDelete")
	})
}

func TestKeepsUsingSendMailForSmallMail(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	err := send(t, client, mail.Message{
		Text:        "Hi",
		Attachments: []mail.Attachment{mail.AttachData(bytes.Repeat([]byte("a"), 1_000_000), "small.bin")},
	})
	if err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool { return req.URL == sendURL })
	graph.AssertNotSent(func(req *httpclienttest.Request) bool { return req.URL == messagesURL })
}

func TestDeletesTheDraftWhenAnUploadFails(t *testing.T) {
	client := newApp(t)
	graph := fake(client).
		Respond(draftURL+"/attachments/createUploadSession", httpclienttest.JSON(map[string]any{"uploadUrl": uploadURL})).
		Respond(uploadURL, httpclienttest.Status(500)).
		Respond(draftURL+"/permanentDelete", httpclienttest.Status(204)).
		Respond(messagesURL, httpclienttest.JSON(map[string]any{"id": "draft-id", "internetMessageId": "<abc@example.test>"}))

	err := send(t, client, largeMessage())

	if err == nil || !strings.Contains(err.Error(), "uploading an attachment") {
		t.Fatalf("got %v, want the failed upload", err)
	}
	graph.AssertSent(func(req *httpclienttest.Request) bool { return req.URL == draftURL+"/permanentDelete" })
	graph.AssertNotSent(func(req *httpclienttest.Request) bool { return req.URL == draftURL+"/send" })
}

func TestExplainsTheMissingMailReadWritePermission(t *testing.T) {
	client := newApp(t)
	fake(client).Respond(messagesURL, httpclienttest.Status(403))

	err := send(t, client, largeMessage())

	if !errors.Is(err, msgraphmail.ErrMissingMailReadWritePermission) || !strings.Contains(err.Error(), "Mail.ReadWrite") {
		t.Fatalf("got %v, want ErrMissingMailReadWritePermission", err)
	}
	if status, ok := errors.AsType[*httpclient.StatusError](err); !ok || status.Response.Status != 403 || !permanent(err) {
		t.Fatalf("got %v, want the 403 kept so a queued email fails for good", err)
	}
}
