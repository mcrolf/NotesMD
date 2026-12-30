// Package auth owns accounts: registration, login, access tokens, and account deletion.
package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

// Outcomes the HTTP layer turns into error responses.
var (
	ErrRegistrationDisabled = errors.New("registration is disabled")
	ErrDuplicateUsername    = errors.New("username already taken")
	ErrInvalidCredentials   = errors.New("invalid username or password")
	ErrInvalidToken         = errors.New("invalid or expired token")
)

// Password hashing settings, the same as Spring's BCryptPasswordEncoder defaults.
const (
	bcryptCost     = 10
	bcryptMaxBytes = 72
)

// unknownUserHash is checked when no user matches, so that sign-in takes as long as for a real username.
// It is the hash of a random password that nobody kept.
const unknownUserHash = "$2a$10$nB/6ZPkOMNSKQq0cgquEFOq8ACZL2SLibZdfYPpStp6fPVxjDWcxS"

// unownedNotesUserID is the placeholder account from migration V2. It must never sign in.
var unownedNotesUserID = uuid.MustParse("00000000-0000-4000-8000-000000000001")

// Service manages accounts in the users table.
type Service struct {
	pool                *pgxpool.Pool
	tokens              *TokenService
	throttle            *LoginThrottle
	registrationEnabled bool
}

// Session is the result of a successful login.
type Session struct {
	AccessToken string
	ExpiresIn   time.Duration
	Username    string
}

// NewService wires account operations to the database, token signing, and login lockouts.
func NewService(pool *pgxpool.Pool, tokens *TokenService, throttle *LoginThrottle, registrationEnabled bool) *Service {
	return &Service{pool: pool, tokens: tokens, throttle: throttle, registrationEnabled: registrationEnabled}
}

// Register creates an account and returns its id and trimmed username.
func (s *Service) Register(ctx context.Context, username, password string) (uuid.UUID, string, error) {
	if !s.registrationEnabled {
		return uuid.Nil, "", ErrRegistrationDisabled
	}
	username = trimUsername(username)
	hash, err := bcrypt.GenerateFromPassword(bcryptInput(password), bcryptCost)
	if err != nil {
		return uuid.Nil, "", fmt.Errorf("hash password: %w", err)
	}
	userID := uuid.New()
	inserted, err := s.pool.Exec(ctx,
		`INSERT INTO users (id, username, password_hash, created_at, updated_at)
		 VALUES ($1, $2, $3, now(), now()) ON CONFLICT (username) DO NOTHING`,
		userID, username, string(hash))
	if err != nil {
		return uuid.Nil, "", fmt.Errorf("insert user: %w", err)
	}
	if inserted.RowsAffected() == 0 {
		return uuid.Nil, "", ErrDuplicateUsername
	}
	return userID, username, nil
}

// Login checks the password and issues an access token, unless the attempt is locked out.
func (s *Service) Login(ctx context.Context, username, password, clientAddress string) (Session, error) {
	username = trimUsername(username)
	key := attempt{clientAddress: clientAddress, username: username}
	if err := s.throttle.CheckAllowed(key); err != nil {
		return Session{}, err
	}
	userID, err := s.userIDForCredentials(ctx, username, password)
	if errors.Is(err, ErrInvalidCredentials) {
		s.throttle.RecordFailure(key)
	}
	if err != nil {
		return Session{}, err
	}
	s.throttle.RecordSuccess(key)
	token, err := s.tokens.CreateAccessToken(userID, username, time.Now())
	if err != nil {
		return Session{}, fmt.Errorf("sign access token: %w", err)
	}
	return Session{AccessToken: token, ExpiresIn: s.tokens.ttl, Username: username}, nil
}

// userIDForCredentials always checks one password hash. Answering faster for unknown usernames would reveal them.
func (s *Service) userIDForCredentials(ctx context.Context, username, password string) (uuid.UUID, error) {
	var userID uuid.UUID
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT id, password_hash FROM users WHERE username = $1`, username).
		Scan(&userID, &hash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, fmt.Errorf("find user by username: %w", err)
	}
	canSignIn := err == nil && userID != unownedNotesUserID
	if !canSignIn {
		hash = unknownUserHash
	}
	passwordMatches := bcrypt.CompareHashAndPassword([]byte(hash), bcryptInput(password)) == nil
	if !canSignIn || !passwordMatches {
		return uuid.Nil, ErrInvalidCredentials
	}
	return userID, nil
}

// LiveUserID returns the token's user id when that user still exists and has not revoked the token.
func (s *Service) LiveUserID(ctx context.Context, token string) (uuid.UUID, error) {
	userID, issuedAt, err := s.tokens.ParseAndValidate(token)
	if err != nil {
		return uuid.Nil, ErrInvalidToken
	}
	var tokensValidAfter *time.Time
	err = s.pool.QueryRow(ctx, `SELECT tokens_valid_after FROM users WHERE id = $1`, userID).Scan(&tokensValidAfter)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrInvalidToken
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("find token owner: %w", err)
	}
	if tokensValidAfter != nil && !issuedAt.After(*tokensValidAfter) {
		return uuid.Nil, ErrInvalidToken
	}
	return userID, nil
}

// SignOutEverywhere revokes every access token issued so far. JWT iat has whole-second precision, so the
// cutoff is truncated to the second and a token issued within that second is revoked too.
func (s *Service) SignOutEverywhere(ctx context.Context, userID uuid.UUID) error {
	cutoff := time.Now().Truncate(time.Second)
	_, err := s.pool.Exec(ctx,
		`UPDATE users SET tokens_valid_after = $2, updated_at = now() WHERE id = $1`, userID, cutoff)
	if err != nil {
		return fmt.Errorf("revoke access tokens: %w", err)
	}
	slog.Info("Signed out account everywhere", "userId", userID)
	return nil
}

// DeleteAccount removes the user with all of their notes, or nothing at all.
func (s *Service) DeleteAccount(ctx context.Context, userID uuid.UUID) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM notes WHERE owner_id = $1`, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
		return err
	})
	if err != nil {
		return fmt.Errorf("delete account: %w", err)
	}
	slog.Info("Deleted account", "userId", userID)
	return nil
}

// trimUsername matches Java's String.trim, so both APIs store and look up the same username.
func trimUsername(username string) string {
	return strings.TrimFunc(username, func(r rune) bool { return r <= ' ' })
}

// bcryptInput cuts the password where BCrypt stops reading. Spring does this silently; Go returns an error instead.
func bcryptInput(password string) []byte {
	return []byte(password)[:min(len(password), bcryptMaxBytes)]
}
