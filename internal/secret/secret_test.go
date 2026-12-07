package secret

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestDefaultCost(t *testing.T) {
	t.Parallel()
	h, err := HashPassword("correct horse battery", 0)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := bcrypt.Cost([]byte(h)); err != nil || c != DefaultBcryptCost || DefaultBcryptCost != 12 {
		t.Fatalf("cost %d (%v), want 12", c, err)
	}
	if bcrypt.CompareHashAndPassword([]byte(h), []byte("correct horse battery")) != nil {
		t.Fatal("hash does not verify")
	}
}

func TestCostBounds(t *testing.T) {
	t.Parallel()
	for in, want := range map[int]int{0: 12, 1: bcrypt.MinCost, 4: 4, 10: 10, 99: bcrypt.MaxCost} {
		if got := Cost(in); got != want {
			t.Errorf("Cost(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestRandomPassword(t *testing.T) {
	t.Parallel()
	a, b := RandomPassword(), RandomPassword()
	if len(a) != 24 || a == b {
		t.Fatalf("%q %q", a, b)
	}
}
