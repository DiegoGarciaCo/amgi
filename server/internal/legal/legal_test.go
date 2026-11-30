package legal

import (
	"strings"
	"testing"
)

func TestRender(t *testing.T) {
	info := Info{AppName: "Study Together", OrgName: "Grace Church", ContactEmail: "help@example.org", SourceURL: "https://github.com/x/y"}
	for page, must := range map[string][]string{
		"privacy": {"Grace Church", "Delete my account", "Sign in with Apple identifier", "help@example.org"},
		"terms":   {"no tolerance for objectionable content", "within 24 hours", "https://github.com/x/y", "Affero"},
		"support": {"Report", "Block", "help@example.org"},
	} {
		html, err := Render(page, info)
		if err != nil {
			t.Fatalf("%s: %v", page, err)
		}
		for _, s := range must {
			if !strings.Contains(string(html), s) {
				t.Errorf("%s is missing %q", page, s)
			}
		}
	}
	// Escaping: an org name can't inject markup.
	html, _ := Render("privacy", Info{OrgName: "<script>x</script>"})
	if strings.Contains(string(html), "<script>x") {
		t.Fatal("org name not escaped")
	}
}
