package secret

import (
	"crypto/rand"
	"encoding/base32"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const DefaultBcryptCost = 12

func Cost(configured int) int {
	switch {
	case configured == 0:
		return DefaultBcryptCost
	case configured < bcrypt.MinCost:
		return bcrypt.MinCost
	case configured > bcrypt.MaxCost:
		return bcrypt.MaxCost
	}
	return configured
}

func HashPassword(pw string, cost int) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(pw), Cost(cost))
	return string(h), err
}

func RandomPassword() string {
	b := make([]byte, 15)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.StdEncoding.EncodeToString(b))
}
