package writeapi

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"math/big"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxDisplayRunes = 40

func nameAdjectives() []string {
	return []string{
		"Quiet", "Brave", "Amber", "Gentle", "Swift", "Bright", "Calm", "Clever",
		"Eager", "Fair", "Kind", "Lucky", "Merry", "Noble", "Plain", "Steady",
	}
}

func nameNouns() []string {
	return []string{
		"Heron", "Maple", "Otter", "Cedar", "Finch", "Harbor", "Meadow", "Willow",
		"Badger", "Comet", "Falcon", "Lantern", "Pebble", "River", "Sparrow", "Thistle",
	}
}

// randomInt returns a uniform value in [0, n).
func randomInt(n int) (int, error) {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0, fmt.Errorf("random: %w", err)
	}
	return int(v.Int64()), nil
}

// pseudonym returns a generated display name such as "Quiet Heron 4821", the
// pseudonymous default of a new account (the person may change it).
func pseudonym() (string, error) {
	const digits = 10000
	adjectives, nouns := nameAdjectives(), nameNouns()
	a, err := randomInt(len(adjectives))
	if err != nil {
		return "", err
	}
	n, err := randomInt(len(nouns))
	if err != nil {
		return "", err
	}
	d, err := randomInt(digits)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s %s %04d", adjectives[a], nouns[n], d), nil
}

// randomToken returns n random bytes as unpadded base64url.
func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// cleanDisplayName trims space and reports whether the name is acceptable:
// 1 to 40 characters, no control characters.
func cleanDisplayName(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > maxDisplayRunes || !utf8.ValidString(s) {
		return "", false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return s, true
}
