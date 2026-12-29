// Package account validates names shared by the login screen and server.
package account

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"
)

//go:embed luban/tbaccount.json
var table []byte

type Rules struct {
	MinLength int `json:"minLength"`
	MaxLength int `json:"maxLength"`
}

func Load() (Rules, error) {
	var rows []Rules
	dec := json.NewDecoder(bytes.NewReader(table))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rows); err != nil {
		return Rules{}, err
	}
	if len(rows) != 1 || rows[0].MinLength < 2 || rows[0].MaxLength < rows[0].MinLength {
		return Rules{}, errors.New("account: expected one valid length range")
	}
	return rows[0], nil
}

// Normalize checks the original bytes before case folding. Unicode letters,
// decimal digits outside ASCII, and surrounding whitespace are not aliases.
func (r Rules) Normalize(s string) (string, bool) {
	if len(s) < r.MinLength || len(s) > r.MaxLength {
		return "", false
	}
	letter, digit := false, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			letter = true
		case c >= '0' && c <= '9':
			digit = true
		default:
			return "", false
		}
	}
	if !letter || !digit {
		return "", false
	}
	return strings.ToLower(s), true
}
