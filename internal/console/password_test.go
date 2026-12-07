package console

import "testing"

func TestPasswordPolicy(t *testing.T) {
	t.Parallel()
	for _, p := range []PasswordPolicy{{MinLength: 5}, {MinLength: 65}, {MinLength: 8, MinUpper: -1}, {MinLength: 8, MinSymbols: 17}, {MinLength: 64, MinUpper: 16, MinLower: 16, MinDigits: 16, MinSymbols: 16 + 1}} {
		if p.validate() == nil {
			t.Fatalf("%+v accepted", p)
		}
	}
	if err := (PasswordPolicy{MinLength: 6}).validate(); err != nil {
		t.Fatalf("floor rejected: %v", err)
	}
	p := PasswordPolicy{MinLength: 8, MinUpper: 1, MinLower: 1, MinDigits: 2, MinSymbols: 1}
	for pw, ok := range map[string]bool{
		"Ab12!xyz":               true,
		"Äb12!xyz":               true,
		"ab12!xyz":               false,
		"AB12!XYZ":               false,
		"Ab1!xyzw":               false,
		"Ab12xyzw":               false,
		"Ab1!":                   false,
		"alice":                  false,
		string(make([]byte, 73)): false,
	} {
		if got := p.check(pw, "alice") == ""; got != ok {
			t.Fatalf("%q: ok=%v, want %v (%s)", pw, got, ok, p.check(pw, "alice"))
		}
	}
	if DefaultPasswordPolicy.check("short", "x") == "" || DefaultPasswordPolicy.check("correct horse battery", "x") != "" {
		t.Fatal("default policy wrong")
	}
}
