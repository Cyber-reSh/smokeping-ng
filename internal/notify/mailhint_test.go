package notify

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// announcesMail matches a text that tells a person a mail is coming or was sent.
var announcesMail = regexp.MustCompile(`(?i)["'` + "`" + `>][^"'` + "`" + `<]*(` +
	`\b(e-?mail|mail)\b[^"'` + "`" + `<]{0,60}\b(was sent|has been sent|is on (its|the) way|will arrive|to confirm)\b|` +
	`\b(we (have )?sent|we will send|we'll send|you will receive|you'll receive)\b[^"'` + "`" + `<]{0,60}\b(e-?mail|mail)\b|` +
	`\bcheck your (e-?mail|mail|inbox)\b)`)

func hasSpamHint(s string) bool {
	return strings.Contains(s, "MailHint") || strings.Contains(strings.ToLower(s), "spam")
}

// Every text that announces a mail has to tell people to look in the spam folder, see MailHint.
func TestTextsThatAnnounceAMailCarryTheSpamFolderHint(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, dir := range []string{"cmd", "internal", filepath.Join("web", "src")} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			ext := filepath.Ext(path)
			if (ext != ".go" && ext != ".ts" && ext != ".tsx") || strings.Contains(filepath.Base(path), "test") {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(raw), "\n") {
				if announcesMail.MatchString(line) && !hasSpamHint(string(raw)) {
					t.Errorf("%s:%d announces a mail without the spam folder hint (notify.MailHint): %s", path, i+1, strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// The guard has to recognise such texts, otherwise it would pass on anything.
func TestTheMailHintGuardRecognisesAnnouncements(t *testing.T) {
	for _, s := range []string{
		`"We sent you an e-mail with a link."`,
		`"The mail was sent."`,
		`<p>Check your inbox.</p>`,
		"`You will receive a mail shortly.`",
	} {
		if !announcesMail.MatchString(s) {
			t.Errorf("not recognised: %s", s)
		}
	}
	for _, s := range []string{`"E-mail address"`, `"Sending mail needs a server name."`, `notify.SendMail(ctx, message)`} {
		if announcesMail.MatchString(s) {
			t.Errorf("recognised although it announces nothing: %s", s)
		}
	}
}
