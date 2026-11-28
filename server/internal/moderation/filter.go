// Package moderation filters objectionable words out of what people post
// (memory tricks, help-request messages). Apple requires a filter for apps with
// user-generated content; this is a deliberately small, predictable one.
package moderation

import (
	"strings"
	"unicode"

	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
)

// defaultTerms are blocked words. Short ones match whole words only (so
// "Dickens" and "class" are fine); longer ones also match inside words.
var defaultTerms = []string{
	"fuck", "fucking", "motherfucker", "shit", "bullshit", "bitch", "cunt", "asshole", "dick", "cock",
	"pussy", "bastard", "whore", "slut", "fag", "faggot", "nigger", "nigga", "retard", "kike",
	"spic", "chink", "tranny", "wetback", "dyke",
}

// Filter checks text against the blocked terms.
type Filter struct {
	whole  map[string]bool // short terms: whole-word match
	inside []string        // terms of 5+ letters: also matched inside words
}

// New builds a filter from the defaults plus extra terms (MODERATION_EXTRA_TERMS).
func New(extra []string) *Filter {
	f := &Filter{whole: map[string]bool{}}
	for _, t := range append(append([]string{}, defaultTerms...), extra...) {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" {
			continue
		}
		f.whole[t] = true
		if len([]rune(t)) >= 5 {
			f.inside = append(f.inside, t)
		}
	}
	return f
}

// leet undoes the obvious character swaps.
var leet = strings.NewReplacer("0", "o", "1", "i", "3", "e", "4", "a", "5", "s", "7", "t", "@", "a", "$", "s", "!", "i")

func words(s string) []string {
	return strings.FieldsFunc(leet.Replace(strings.ToLower(s)), func(r rune) bool {
		return !unicode.IsLetter(r)
	})
}

// Allowed reports whether text contains no blocked term.
func (f *Filter) Allowed(text string) bool {
	for _, w := range words(text) {
		if f.whole[w] {
			return false
		}
		for _, t := range f.inside {
			if strings.Contains(w, t) {
				return false
			}
		}
	}
	return true
}

// Clean trims text, checks its length and the filter, and returns a user-facing error.
func (f *Filter) Clean(text string, max int, what string) (string, error) {
	text = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, text))
	n := len([]rune(text))
	if n == 0 || n > max {
		return "", apperr.BadRequest("%s must be 1-%d characters", what, max)
	}
	if !f.Allowed(text) {
		return "", apperr.BadRequest("please keep it friendly: that %s has a word we don't allow", what)
	}
	return text, nil
}
