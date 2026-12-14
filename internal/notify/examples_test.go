package notify

import "testing"

// The examples shown in the interface and in docs/notifications.md must be accepted by the library.
func TestDocumentedExamplesAreAccepted(t *testing.T) {
	examples := map[string]string{
		"ntfy":       "ntfy://ntfy.sh/my-topic",
		"ntfy auth":  "ntfy://user:password@ntfy.example.org/my-topic",
		"telegram":   "telegram://123456789:AAbbCCddEEffGGhhIIjjKKllMMnnOOppQQr@telegram?chats=-1001234567890",
		"mattermost": "mattermost://mattermost.example.org/abcdefghijklmnopqrstuvwxyz",
		"mail":       "smtp://user:password@mail.example.org:587/?from=spng@example.org&to=me@example.org",
		"webhook":    "generic+https://example.org/hook",
		"gotify":     "gotify://gotify.example.org/AbCdEfGhIjKlMnO",
		"discord":    "discord://abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijklmno@123456789012345678",
		"pushover":   "pushover://shoutrrr:apitoken1234567890123456789012@userkey123456789012345678901234",
	}
	for name, u := range examples {
		if err := (Shoutrrr{}).Validate(u); err != nil {
			t.Errorf("%s: %q is refused: %v", name, u, err)
		}
	}
}
