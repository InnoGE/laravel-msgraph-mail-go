package msgraphmail

import "errors"

var (
	// ErrMissingTenantID means MICROSOFT_GRAPH_TENANT_ID isn't set.
	ErrMissingTenantID = errors.New("msgraphmail: set MICROSOFT_GRAPH_TENANT_ID to the Entra app's Directory (tenant) ID")
	// ErrMissingClientID means MICROSOFT_GRAPH_CLIENT_ID isn't set.
	ErrMissingClientID = errors.New("msgraphmail: set MICROSOFT_GRAPH_CLIENT_ID to the Entra app's Application (client) ID")
	// ErrMissingCredentials means neither a client secret nor a certificate is set.
	ErrMissingCredentials = errors.New("msgraphmail: set MICROSOFT_GRAPH_CLIENT_SECRET, or MICROSOFT_GRAPH_CERTIFICATE and MICROSOFT_GRAPH_PRIVATE_KEY")
	// ErrMissingPrivateKey means a certificate is set without its private key.
	ErrMissingPrivateKey = errors.New("msgraphmail: MICROSOFT_GRAPH_CERTIFICATE needs MICROSOFT_GRAPH_PRIVATE_KEY")
	// ErrInvalidCredentials means the certificate or private key can't be read.
	// The error never contains the key or its passphrase.
	ErrInvalidCredentials = errors.New("msgraphmail: invalid certificate credentials")
	// ErrUntrustedURL means a request to a URL outside the Microsoft Graph API
	// was refused, so the access token isn't sent there.
	ErrUntrustedURL = errors.New("msgraphmail: refusing to send the Microsoft Graph access token outside " + BaseURL)
	// ErrMissingMailReadWritePermission means Microsoft Graph refused to create
	// a draft, which large mail needs.
	ErrMissingMailReadWritePermission = errors.New("msgraphmail: large mail is sent through a draft, which needs the Mail.ReadWrite application permission and the app's access to the sender's mailbox")
)

// missingPermissionError is [ErrMissingMailReadWritePermission] around Graph's
// 403. It wraps only the 403, so the queue still fails the email for good:
// it retries errors that join a non-permanent one.
type missingPermissionError struct{ err error }

func (e missingPermissionError) Error() string {
	return ErrMissingMailReadWritePermission.Error() + ": " + e.err.Error()
}

func (e missingPermissionError) Unwrap() error { return e.err }

func (e missingPermissionError) Is(target error) bool {
	return target == ErrMissingMailReadWritePermission
}
