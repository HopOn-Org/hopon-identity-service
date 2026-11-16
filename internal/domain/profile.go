package domain

import (
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)


func NormalizeProfile(first, last string, email *string) (string, string, *string, error) {
	first, last = strings.TrimSpace(first), strings.TrimSpace(last)

	for _, name := range []string{first, last} {
		if name == "" || utf8.RuneCountInString(name) > 100 || strings.ContainsFunc(name, unicode.IsControl) {
			return "", "", nil, ErrInvalidInput
		}
	}
	if email == nil {
		return first, last, nil, nil
	}

	normalized := strings.ToLower(strings.TrimSpace(*email))
	address, err := mail.ParseAddress(normalized)
	if err != nil || len(normalized) > 254 || address.Address != normalized {
		return "", "", nil, ErrInvalidInput
	}

	return first, last, &normalized, nil
}
