package ripe

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// ErrNotFound is returned when the API answers 404.
var ErrNotFound = errors.New("ripe: object not found")

// ErrNoCredentials is returned for a write call when the client has neither an API key nor a password.
var ErrNoCredentials = errors.New("ripe: no credentials for a write call: set api_key in the provider configuration, or set RIPE_API_KEY. The settings passwords and RIPE_PASSWORDS are deprecated")

// Message is one entry of the API errormessages list. The client keeps the Error and Warning severities.
type Message struct {
	Severity string
	Text     string
	// Attribute is the name of the attribute that the message is about, or empty. The client does not keep the attribute value, because it can hold a secret such as an auth line.
	Attribute string
}

// String returns the text, with the attribute name in front when the message has one.
func (m Message) String() string {
	if m.Attribute == "" {
		return m.Text
	}
	return m.Attribute + ": " + m.Text
}

// APIError is a failed API call. Messages holds the Error severity messages with their arguments filled in.
type APIError struct {
	StatusCode int
	Method     string
	Path       string
	Messages   []Message
}

func (e *APIError) Error() string {
	var texts []string
	for _, m := range e.Messages {
		texts = append(texts, m.String())
	}
	detail := strings.Join(texts, "; ")
	if detail == "" {
		detail = http.StatusText(e.StatusCode)
	}
	return fmt.Sprintf("ripe: %s %s: status %d: %s", e.Method, e.Path, e.StatusCode, detail)
}

// Is makes errors.Is(err, ErrNotFound) true for a 404 answer.
func (e *APIError) Is(target error) bool {
	return target == ErrNotFound && e.StatusCode == http.StatusNotFound
}

// formatMessage fills the %s placeholders of text with args, in order.
func formatMessage(text string, args []string) string {
	var b strings.Builder
	next := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '%' && i+1 < len(text) {
			switch text[i+1] {
			case 's':
				if next < len(args) {
					b.WriteString(args[next])
					next++
				}
				i++
				continue
			case '%':
				b.WriteByte('%')
				i++
				continue
			}
		}
		b.WriteByte(text[i])
	}
	return b.String()
}

func errorMessages(body *wireBody) []Message {
	return messagesOf(body, "Error")
}

// messagesOf returns the messages of one severity. The client drops Info messages.
func messagesOf(body *wireBody, severity string) []Message {
	var out []Message
	for _, m := range body.ErrorMessages.ErrorMessage {
		if !strings.EqualFold(m.Severity, severity) {
			continue
		}
		args := make([]string, len(m.Args))
		for i, a := range m.Args {
			args[i] = a.Value
		}
		msg := Message{Severity: m.Severity, Text: formatMessage(m.Text, args)}
		if m.Attribute != nil {
			msg.Attribute = m.Attribute.Name
		}
		out = append(out, msg)
	}
	return out
}
