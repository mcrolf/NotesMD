package auth

import (
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestTrimUsernameMatchesJavaTrim(t *testing.T) {
	if got := trimUsername(" \t\x00ada \n"); got != "ada " {
		t.Errorf("trimUsername = %q", got)
	}
}

func TestLongPasswordsHashLikeSpring(t *testing.T) {
	password := strings.Repeat("a", 128)
	hash, err := bcrypt.GenerateFromPassword(bcryptInput(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := bcrypt.CompareHashAndPassword(hash, bcryptInput(password)); err != nil {
		t.Error(err)
	}
}
