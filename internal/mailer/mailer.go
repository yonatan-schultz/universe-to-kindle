package mailer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime"
	"os"
	"path/filepath"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	gmail "google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"
)

// Mailer sends emails via the Gmail API using OAuth2.
type Mailer struct {
	oauthCfg  *oauth2.Config
	tokenFile string
	fromEmail string
}

// New creates a Mailer from OAuth credentials.
func New(clientID, clientSecret, redirectURI, tokenFile, fromEmail string) *Mailer {
	cfg := &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURI,
		Scopes:       []string{gmail.GmailSendScope},
		Endpoint:     google.Endpoint,
	}
	return &Mailer{
		oauthCfg:  cfg,
		tokenFile: tokenFile,
		fromEmail: fromEmail,
	}
}

// IsAuthorized returns true if a valid token file exists.
func (m *Mailer) IsAuthorized() bool {
	_, err := m.loadToken()
	return err == nil
}

// AuthURL returns the Google consent URL for the OAuth flow.
func (m *Mailer) AuthURL(state string) string {
	return m.oauthCfg.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.ApprovalForce)
}

// ExchangeCode exchanges an authorization code for a token and saves it.
func (m *Mailer) ExchangeCode(ctx context.Context, code string) error {
	token, err := m.oauthCfg.Exchange(ctx, code)
	if err != nil {
		return fmt.Errorf("exchange code: %w", err)
	}
	return m.saveToken(token)
}

// SendText sends a plain-text email with no attachment — used for testing.
func (m *Mailer) SendText(ctx context.Context, to, subject, body string) error {
	svc, err := m.gmailService(ctx)
	if err != nil {
		return err
	}
	raw := buildTextMessage(m.fromEmail, to, subject, body)
	msg := &gmail.Message{Raw: base64.URLEncoding.EncodeToString(raw)}
	_, err = svc.Users.Messages.Send("me", msg).Context(ctx).Do()
	return err
}

// Send sends a file to the given to address via Gmail.
func (m *Mailer) Send(ctx context.Context, to, subject, body, attachmentPath string) error {
	svc, err := m.gmailService(ctx)
	if err != nil {
		return err
	}

	content, err := os.ReadFile(attachmentPath)
	if err != nil {
		return fmt.Errorf("read attachment: %w", err)
	}

	filename := filepath.Base(attachmentPath)
	mimeType := mimeForFile(filename)

	raw := buildMessage(m.fromEmail, to, subject, body, filename, mimeType, content)
	msg := &gmail.Message{Raw: base64.URLEncoding.EncodeToString(raw)}

	_, err = svc.Users.Messages.Send("me", msg).Context(ctx).Do()
	return err
}

func (m *Mailer) gmailService(ctx context.Context) (*gmail.Service, error) {
	token, err := m.loadToken()
	if err != nil {
		return nil, fmt.Errorf("not authorized: run OAuth flow first: %w", err)
	}
	tokenSource := m.oauthCfg.TokenSource(ctx, token)
	svc, err := gmail.NewService(ctx, option.WithTokenSource(tokenSource))
	if err != nil {
		return nil, fmt.Errorf("gmail service: %w", err)
	}

	// Persist refreshed token.
	newToken, err := tokenSource.Token()
	if err == nil && newToken.AccessToken != token.AccessToken {
		_ = m.saveToken(newToken)
	}
	return svc, nil
}

func (m *Mailer) loadToken() (*oauth2.Token, error) {
	f, err := os.Open(m.tokenFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var t oauth2.Token
	if err := json.NewDecoder(f).Decode(&t); err != nil {
		return nil, err
	}
	if !t.Valid() {
		// Token expired — try to refresh via token source.
		ts := m.oauthCfg.TokenSource(context.Background(), &t)
		refreshed, err := ts.Token()
		if err != nil {
			return nil, fmt.Errorf("token expired and refresh failed: %w", err)
		}
		_ = m.saveToken(refreshed)
		return refreshed, nil
	}
	return &t, nil
}

func (m *Mailer) saveToken(t *oauth2.Token) error {
	// 0600 — readable only by the owning process/user.
	f, err := os.OpenFile(m.tokenFile, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(t)
}

// buildMessage constructs a multipart MIME email message.
func buildMessage(from, to, subject, body, filename, mimeType string, attachment []byte) []byte {
	boundary := "boundary_universe_to_kindle"
	encodedAttachment := base64.StdEncoding.EncodeToString(attachment)

	var msg []byte
	msg = append(msg, fmt.Sprintf("From: %s\r\n", from)...)
	msg = append(msg, fmt.Sprintf("To: %s\r\n", to)...)
	msg = append(msg, fmt.Sprintf("Subject: %s\r\n", subject)...)
	msg = append(msg, "MIME-Version: 1.0\r\n"...)
	msg = append(msg, fmt.Sprintf("Content-Type: multipart/mixed; boundary=%s\r\n", boundary)...)
	msg = append(msg, "\r\n"...)

	// Body part
	msg = append(msg, fmt.Sprintf("--%s\r\n", boundary)...)
	msg = append(msg, "Content-Type: text/plain; charset=utf-8\r\n\r\n"...)
	msg = append(msg, body...)
	msg = append(msg, "\r\n"...)

	// Attachment part
	msg = append(msg, fmt.Sprintf("--%s\r\n", boundary)...)
	msg = append(msg, fmt.Sprintf("Content-Type: %s; name=\"%s\"\r\n", mimeType, filename)...)
	msg = append(msg, "Content-Transfer-Encoding: base64\r\n"...)
	msg = append(msg, fmt.Sprintf("Content-Disposition: attachment; filename=\"%s\"\r\n\r\n", filename)...)

	// Write base64 in 76-char lines
	for i := 0; i < len(encodedAttachment); i += 76 {
		end := i + 76
		if end > len(encodedAttachment) {
			end = len(encodedAttachment)
		}
		msg = append(msg, encodedAttachment[i:end]...)
		msg = append(msg, "\r\n"...)
	}

	msg = append(msg, fmt.Sprintf("--%s--\r\n", boundary)...)
	return msg
}

func buildTextMessage(from, to, subject, body string) []byte {
	var msg []byte
	msg = append(msg, fmt.Sprintf("From: %s\r\n", from)...)
	msg = append(msg, fmt.Sprintf("To: %s\r\n", to)...)
	msg = append(msg, fmt.Sprintf("Subject: %s\r\n", subject)...)
	msg = append(msg, "MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n"...)
	msg = append(msg, body...)
	return msg
}

func mimeForFile(filename string) string {
	ext := filepath.Ext(filename)
	t := mime.TypeByExtension(ext)
	if t != "" {
		return t
	}
	switch ext {
	case ".mobi":
		return "application/x-mobipocket-ebook"
	case ".epub":
		return "application/epub+zip"
	case ".azw3":
		return "application/vnd.amazon.ebook"
	default:
		return "application/octet-stream"
	}
}
