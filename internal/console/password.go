package console

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/MateoV101/shadowsync-server/internal/httpx"
)

const (
	HardMinPasswordLen = 6
	MaxPasswordLen     = 64
	maxPasswordBytes   = 72
	maxClassMin        = 16
	policyKey          = "password_policy"
)

type PasswordPolicy struct {
	MinLength  int `json:"min_length"`
	MinUpper   int `json:"min_upper"`
	MinLower   int `json:"min_lower"`
	MinDigits  int `json:"min_digits"`
	MinSymbols int `json:"min_symbols"`
}

var DefaultPasswordPolicy = PasswordPolicy{MinLength: MinPasswordLen}

func (p PasswordPolicy) validate() error {
	if p.MinLength < HardMinPasswordLen || p.MinLength > MaxPasswordLen {
		return fmt.Errorf("minimum length must be between %d and %d", HardMinPasswordLen, MaxPasswordLen)
	}
	for _, n := range []int{p.MinUpper, p.MinLower, p.MinDigits, p.MinSymbols} {
		if n < 0 || n > maxClassMin {
			return fmt.Errorf("each character minimum must be between 0 and %d", maxClassMin)
		}
	}
	if p.MinUpper+p.MinLower+p.MinDigits+p.MinSymbols > MaxPasswordLen {
		return fmt.Errorf("the character minimums add up to more than %d", MaxPasswordLen)
	}
	return nil
}

func (p PasswordPolicy) check(pw, username string) string {
	var upper, lower, digits, symbols int
	for _, r := range pw {
		switch {
		case unicode.IsUpper(r):
			upper++
		case unicode.IsLower(r):
			lower++
		case unicode.IsDigit(r):
			digits++
		case !unicode.IsLetter(r):
			symbols++
		}
	}
	plural := func(n int, what string) string {
		if n == 1 {
			return "1 " + what
		}
		return fmt.Sprintf("%d %ss", n, what)
	}
	switch {
	case len(pw) > maxPasswordBytes:
		return fmt.Sprintf("password must be at most %d bytes", maxPasswordBytes)
	case utf8.RuneCountInString(pw) < p.MinLength:
		return fmt.Sprintf("password must be at least %d characters", p.MinLength)
	case strings.EqualFold(pw, username):
		return "password must not equal the username"
	case upper < p.MinUpper:
		return "password needs at least " + plural(p.MinUpper, "uppercase letter")
	case lower < p.MinLower:
		return "password needs at least " + plural(p.MinLower, "lowercase letter")
	case digits < p.MinDigits:
		return "password needs at least " + plural(p.MinDigits, "digit")
	case symbols < p.MinSymbols:
		return "password needs at least " + plural(p.MinSymbols, "symbol")
	}
	return ""
}

func (c *Console) passwordPolicy(ctx context.Context) PasswordPolicy {
	v, err := c.store.Setting(ctx, policyKey)
	if err != nil {
		c.log.Error("password policy read failed", "err", err)
		return DefaultPasswordPolicy
	}
	var p PasswordPolicy
	if v == nil || json.Unmarshal(v, &p) != nil || p.validate() != nil {
		return DefaultPasswordPolicy
	}
	return p
}

func (c *Console) checkPassword(ctx context.Context, pw, username string) string {
	return c.passwordPolicy(ctx).check(pw, username)
}

func (c *Console) handleGetPasswordPolicy(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, c.passwordPolicy(r.Context()))
}

func (c *Console) handlePutPasswordPolicy(w http.ResponseWriter, r *http.Request) {
	var p PasswordPolicy
	if !readBody(w, r, &p) {
		return
	}
	if err := p.validate(); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	b, _ := json.Marshal(p)
	err := c.store.SetSetting(r.Context(), policyKey, b)
	c.audit(r, "password-policy", "password", err == nil, string(b)+" "+errString(err))
	if err != nil {
		c.storeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}
