package auth

import (
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// publishedSecret was once a committed default, so anyone could sign tokens with it.
const publishedSecret = "local-dev-only-jwt-signing-key-not-for-production-use"

// TokenService issues and verifies access tokens that the Spring Boot API also accepts, and the reverse.
type TokenService struct {
	key       []byte
	algorithm jwt.SigningMethod
	issuer    string
	ttl       time.Duration
	parser    *jwt.Parser
}

type accessTokenClaims struct {
	Username string `json:"username"`
	jwt.RegisteredClaims
}

// NewTokenService refuses example and short secrets, because a known secret lets anyone sign in as any user.
func NewTokenService(secret, issuer string, ttl time.Duration) (*TokenService, error) {
	if strings.HasPrefix(secret, "CHANGE_ME") || secret == publishedSecret {
		return nil, errors.New("JWT_SECRET is a published example value; generate one with: openssl rand -base64 48")
	}
	if len(secret) < 32 {
		return nil, errors.New("JWT_SECRET must be at least 32 bytes (UTF-8)")
	}
	algorithm := signingMethodFor(len(secret))
	return &TokenService{
		key:       []byte(secret),
		algorithm: algorithm,
		issuer:    issuer,
		ttl:       ttl,
		parser: jwt.NewParser(
			jwt.WithValidMethods([]string{algorithm.Alg()}),
			jwt.WithIssuer(issuer),
			jwt.WithExpirationRequired()),
	}, nil
}

// signingMethodFor follows JJWT, which picks the strongest HMAC the key length allows.
func signingMethodFor(keyBytes int) jwt.SigningMethod {
	switch {
	case keyBytes >= 64:
		return jwt.SigningMethodHS512
	case keyBytes >= 48:
		return jwt.SigningMethodHS384
	default:
		return jwt.SigningMethodHS256
	}
}

// CreateAccessToken signs a token whose subject is the user id.
func (s *TokenService) CreateAccessToken(userID uuid.UUID, username string, now time.Time) (string, error) {
	claims := accessTokenClaims{
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			Issuer:    s.issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.ttl)),
		},
	}
	return jwt.NewWithClaims(s.algorithm, claims).SignedString(s.key)
}

// ParseAndValidate returns the user id and issue time of a correctly signed, unexpired token.
func (s *TokenService) ParseAndValidate(token string) (uuid.UUID, time.Time, error) {
	var claims accessTokenClaims
	_, err := s.parser.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) { return s.key, nil })
	if err != nil {
		return uuid.Nil, time.Time{}, err
	}
	if claims.IssuedAt == nil {
		return uuid.Nil, time.Time{}, errors.New("access token has no iat claim")
	}
	userID, err := uuid.Parse(claims.Subject)
	if err != nil {
		return uuid.Nil, time.Time{}, err
	}
	return userID, claims.IssuedAt.Time, nil
}
