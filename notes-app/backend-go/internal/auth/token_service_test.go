package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const testIssuer = "notesmd-api"

func newTestTokens(t *testing.T, secret string) *TokenService {
	t.Helper()
	tokens, err := NewTokenService(secret, testIssuer, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}

func TestAccessTokenRoundTrip(t *testing.T) {
	tokens := newTestTokens(t, strings.Repeat("k", 64))
	userID, now := uuid.New(), time.Now()
	token, err := tokens.CreateAccessToken(userID, "ada", now)
	if err != nil {
		t.Fatal(err)
	}
	gotID, issuedAt, err := tokens.ParseAndValidate(token)
	if err != nil || gotID != userID || issuedAt.Unix() != now.Unix() {
		t.Errorf("ParseAndValidate = %s, %s, %v", gotID, issuedAt, err)
	}
}

func TestParseAndValidateRefusesUntrustedTokens(t *testing.T) {
	tokens := newTestTokens(t, strings.Repeat("k", 64))
	sign := func(key any, method jwt.SigningMethod, issuer string, expires time.Time) string {
		claims := jwt.RegisteredClaims{
			Subject: uuid.NewString(), Issuer: issuer,
			IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(expires),
		}
		token, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	later := time.Now().Add(time.Hour)
	for name, token := range map[string]string{
		"other key":    sign([]byte(strings.Repeat("x", 64)), jwt.SigningMethodHS512, testIssuer, later),
		"no signature": sign(jwt.UnsafeAllowNoneSignatureType, jwt.SigningMethodNone, testIssuer, later),
		"other issuer": sign(tokens.key, jwt.SigningMethodHS512, "someone-else", later),
		"expired":      sign(tokens.key, jwt.SigningMethodHS512, testIssuer, time.Now().Add(-time.Minute)),
		"not a token":  "x",
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := tokens.ParseAndValidate(token); err == nil {
				t.Error("token was accepted")
			}
		})
	}
}

func TestSigningAlgorithmFollowsKeyLength(t *testing.T) {
	for length, want := range map[int]string{32: "HS256", 47: "HS256", 48: "HS384", 63: "HS384", 64: "HS512"} {
		if got := newTestTokens(t, strings.Repeat("k", length)).algorithm.Alg(); got != want {
			t.Errorf("%d byte key uses %s, want %s", length, got, want)
		}
	}
}

func TestNewTokenServiceRefusesUnsafeSecrets(t *testing.T) {
	for _, secret := range []string{"", "short", publishedSecret, "CHANGE_ME_generate_with_openssl_rand_base64_48"} {
		if _, err := NewTokenService(secret, testIssuer, time.Hour); err == nil {
			t.Errorf("secret %q was accepted", secret)
		}
	}
}
