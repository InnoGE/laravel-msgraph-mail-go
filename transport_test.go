package msgraphmail_test

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/httpclient"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"

	msgraphmail "github.com/InnoGE/laravel-msgraph-mail-go"
)

func send(t testing.TB, client *laraveltest.Client, message mail.Message) error {
	t.Helper()

	return mail.To(mail.Addr("reader@example.test")).Send(client.Context(), message)
}

func TestSendsHTMLMailWithTheAccessToken(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	if err := send(t, client, mail.Message{Subject: "Hello", HTML: "<p>Hi</p>", Text: "Hi"}); err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		b, message := body(t, req), message(t, req)
		return req.URL == sendURL &&
			req.HasHeader("Authorization", "Bearer graph-token") &&
			b["saveToSentItems"] == false &&
			message["subject"] == "Hello" &&
			equalJSON(message["body"], map[string]any{"contentType": "HTML", "content": "<p>Hi</p>"}) &&
			equalJSON(message["from"], map[string]any{"emailAddress": map[string]any{"address": "sender@example.test", "name": "Laravel"}}) &&
			equalJSON(message["toRecipients"], []any{map[string]any{"emailAddress": map[string]any{"address": "reader@example.test"}}}) &&
			equalJSON(message["attachments"], []any{})
	})
}

func TestSendsTextMail(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	if err := send(t, client, mail.Message{Subject: "Plain", Text: "Just text"}); err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		return equalJSON(message(t, req)["body"], map[string]any{"contentType": "Text", "content": "Just text"})
	})
}

func TestKeepsCCBCCReplyToAndDisplayNamesApart(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	err := mail.To(mail.Addr("reader@example.test", "Reader")).Send(client.Context(), mail.Message{
		Text:    "Hi",
		CC:      []mail.Address{mail.Addr("cc@example.test", "Carbon Copy")},
		BCC:     []mail.Address{mail.Addr("bcc@example.test")},
		ReplyTo: []mail.Address{mail.Addr("replies@example.test")},
	})
	if err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		message := message(t, req)
		return equalJSON(message["toRecipients"], []any{map[string]any{"emailAddress": map[string]any{"address": "reader@example.test", "name": "Reader"}}}) &&
			equalJSON(message["ccRecipients"], []any{map[string]any{"emailAddress": map[string]any{"address": "cc@example.test", "name": "Carbon Copy"}}}) &&
			equalJSON(message["bccRecipients"], []any{map[string]any{"emailAddress": map[string]any{"address": "bcc@example.test"}}}) &&
			equalJSON(message["replyTo"], []any{map[string]any{"emailAddress": map[string]any{"address": "replies@example.test"}}})
	})
}

func TestSendsFromTheMailboxTheMessageNames(t *testing.T) {
	client := newApp(t)
	other := "https://graph.microsoft.com/v1.0/users/other%40example.test/sendMail"
	graph := fake(client).Respond(other, httpclienttest.Status(202))

	if err := send(t, client, mail.Message{Text: "Hi", From: mail.Addr("other@example.test")}); err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool { return req.URL == other })
}

func TestSerializesAttachmentsWithTheirContentTypes(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	err := send(t, client, mail.Message{
		Text: "See attached",
		Attachments: []mail.Attachment{
			mail.AttachData([]byte("first"), "notes.txt").WithMime("text/plain"),
			mail.AttachData([]byte("%PDF"), "invoice.pdf"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		return equalJSON(message(t, req)["attachments"], []any{
			map[string]any{"@odata.type": "#microsoft.graph.fileAttachment", "contentBytes": "Zmlyc3Q=", "contentType": "text/plain", "isInline": false, "name": "notes.txt"},
			map[string]any{"@odata.type": "#microsoft.graph.fileAttachment", "contentBytes": "JVBERg==", "contentType": "application/pdf", "isInline": false, "name": "invoice.pdf"},
		})
	})
}

func TestSendsInlineImagesNextToRegularAttachments(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	err := send(t, client, mail.Message{
		HTML:        `<img src="cid:logo">`,
		Inline:      map[string]mail.Attachment{"logo": mail.AttachData([]byte("png"), "logo.png")},
		Attachments: []mail.Attachment{mail.AttachData([]byte("text"), "terms.txt")},
	})
	if err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		attachments, _ := message(t, req)["attachments"].([]any)
		inline, regular := 0, 0
		for _, a := range attachments {
			a := a.(map[string]any)
			switch {
			case a["contentId"] == "logo" && a["isInline"] == true && a["contentType"] == "image/png":
				inline++
			case a["name"] == "terms.txt" && a["contentId"] == nil && a["isInline"] == false:
				regular++
			}
		}
		return len(attachments) == 2 && inline == 1 && regular == 1
	})
}

func TestForwardsOnlyCustomXHeaders(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	err := send(t, client, mail.Message{
		Text:    "Hi",
		Headers: map[string]string{"X-Campaign": "spring", "List-Unsubscribe": "<mailto:leave@example.test>"},
		Tags:    map[string]string{"category": "welcome"},
	})
	if err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		return equalJSON(message(t, req)["internetMessageHeaders"], []any{map[string]any{"name": "X-Campaign", "value": "spring"}})
	})
}

func TestOmitsInternetMessageHeadersWithoutCustomHeaders(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	if err := send(t, client, mail.Message{Text: "Hi"}); err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		_, ok := message(t, req)["internetMessageHeaders"]
		return req.URL == sendURL && !ok
	})
}

func TestSavesToSentItemsWhenTheMailerSaysSo(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"MAIL_SAVE_TO_SENT_ITEMS": "true"}))
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	if err := send(t, client, mail.Message{Text: "Hi"}); err != nil {
		t.Fatal(err)
	}
	if err := send(t, client, mail.Message{Text: "Hi", Options: []mail.TransportOption{msgraphmail.SaveToSentItems(false)}}); err != nil {
		t.Fatal(err)
	}

	sent := sentTo(graph, sendURL)
	if len(sent) != 2 || body(t, sent[0])["saveToSentItems"] != true || body(t, sent[1])["saveToSentItems"] != false {
		t.Fatalf("got %d sends, want the first saved and the second not", len(sent))
	}
}

func TestAMessageCanAskToBeSavedToSentItems(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	if err := send(t, client, mail.Message{Text: "Hi", Options: []mail.TransportOption{msgraphmail.SaveToSentItems(true)}}); err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool { return body(t, req)["saveToSentItems"] == true })
}

func TestQueuedMailKeepsItsSaveToSentItemsOption(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	err := mail.To(mail.Addr("reader@example.test")).Queue(client.Context(), mail.Message{
		Text:    "Hi",
		Options: []mail.TransportOption{msgraphmail.SaveToSentItems(true)},
	})
	if err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == sendURL && body(t, req)["saveToSentItems"] == true
	})
}

func TestCachesTheAccessTokenUntilShortlyBeforeItExpires(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))
	tokens := func() int { return len(sentTo(graph, tokenURL)) }
	sendOne := func() {
		t.Helper()
		if err := send(t, client, mail.Message{Text: "Hi"}); err != nil {
			t.Fatal(err)
		}
	}

	client.Freeze()
	sendOne()
	sendOne()
	client.Travel(3539 * time.Second)
	sendOne()
	if tokens() != 1 {
		t.Fatalf("got %d token requests before expiry, want 1", tokens())
	}

	client.Travel(2 * time.Second)
	sendOne()
	if tokens() != 2 {
		t.Fatalf("got %d token requests after expiry, want 2", tokens())
	}
}

func TestRequestsTheTokenWithTheClientSecret(t *testing.T) {
	client := newApp(t)
	graph := fake(client).Respond(sendURL, httpclienttest.Status(202))

	if err := send(t, client, mail.Message{Text: "Hi"}); err != nil {
		t.Fatal(err)
	}

	graph.AssertSent(func(req *httpclienttest.Request) bool {
		form, err := url.ParseQuery(string(req.Body))
		return err == nil && isTokenRequest(req) &&
			form.Get("grant_type") == "client_credentials" &&
			form.Get("client_id") == "client-id" &&
			form.Get("client_secret") == "client-secret" &&
			form.Get("scope") == "https://graph.microsoft.com/.default"
	})
}

func TestFailsWhenTheTokenResponseHasNoAccessToken(t *testing.T) {
	client := newApp(t)
	graph := httpclienttest.New(client).
		Respond(tokenURL, httpclienttest.JSON(map[string]any{"token_type": "Bearer"})).
		PreventStrayRequests()

	err := send(t, client, mail.Message{Text: "Hi"})

	if err == nil || !strings.Contains(err.Error(), "access_token") {
		t.Fatalf("got %v, want an error about the missing access_token", err)
	}
	graph.AssertSentCount(1)
}

func TestAGraphRejectionKeepsTheHTTPErrorSoQueuesFailForGood(t *testing.T) {
	client := newApp(t)
	fake(client).Respond(sendURL, httpclienttest.JSON(map[string]any{"error": map[string]any{"code": "ErrorInvalidRecipients"}}).WithStatus(400))

	err := send(t, client, mail.Message{Text: "Hi"})

	status, ok := errors.AsType[*httpclient.StatusError](err)
	if !ok || status.Response.Status != 400 {
		t.Fatalf("got %v, want the 400 StatusError in the chain", err)
	}
	if !strings.Contains(err.Error(), "sending the email") {
		t.Fatalf("got %v, want the failed step named", err)
	}
}
