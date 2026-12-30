package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/migrations"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/testdb"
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

func TestUnknownUserHashCostsAsMuchAsARealOne(t *testing.T) {
	if cost, err := bcrypt.Cost([]byte(unknownUserHash)); err != nil || cost != bcryptCost {
		t.Errorf("cost = %d, %v, want %d", cost, err, bcryptCost)
	}
}

// Sign-in must not reveal which usernames exist by answering faster for the others.
func TestSignInTakesAsLongForUnknownUsernames(t *testing.T) {
	databaseURL := testdb.New(t)
	if err := migrations.Apply(t.Context(), databaseURL); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	service := NewService(pool, nil, nil, true)
	if _, _, err := service.Register(t.Context(), "ada", "correct horse"); err != nil {
		t.Fatal(err)
	}
	known, unknown := fastestRefusal(t, service, "ada"), fastestRefusal(t, service, "nobody")
	if unknown < known/2 {
		t.Errorf("refusing an unknown username took %s, a known one %s", unknown, known)
	}
}

// fastestRefusal is the shortest of several tries, which leaves out pauses caused by other work.
func fastestRefusal(t *testing.T, service *Service, username string) time.Duration {
	t.Helper()
	fastest := time.Hour
	for range 5 {
		started := time.Now()
		_, err := service.userIDForCredentials(t.Context(), username, "wrong password")
		fastest = min(fastest, time.Since(started))
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("error = %v, want ErrInvalidCredentials", err)
		}
	}
	return fastest
}
