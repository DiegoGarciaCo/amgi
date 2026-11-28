package moderation

import "testing"

func TestFilter(t *testing.T) {
	f := New([]string{"blorp"})
	ok := []string{
		"שָׁלוֹם sounds like 'shalom, Charles Dickens'",
		"Think of a class of students saying toda",
		"Assassin? No: assume it's 'ken' (yes)",
	}
	for _, s := range ok {
		if !f.Allowed(s) {
			t.Errorf("blocked %q", s)
		}
	}
	bad := []string{"this is sh1t", "F U C K? no: fucking", "what a b!tch", "BLORP", "motherfuckers"}
	for _, s := range bad {
		if f.Allowed(s) {
			t.Errorf("allowed %q", s)
		}
	}
	if _, err := f.Clean("   ", 500, "tip"); err == nil {
		t.Error("empty tip allowed")
	}
	if got, err := f.Clean("  toda = 'to-dah'\x07 ", 500, "tip"); err != nil || got != "toda = 'to-dah'" {
		t.Errorf("clean = %q, %v", got, err)
	}
}
