package security

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/muse-lab/muse-creative-lab/internal/ports"
)

var (
	errInvalidToken = errors.New("invalid token")
	errExpiredToken = errors.New("expired token")
)

// HMACTokenManager issues and verifies HMAC-SHA256-signed stateless tokens.
// Tokens are JWTs in shape, but our implementation signs with a shared secret
// (HS256). Swap for an asymmetric signer when horizontal scaling demands it.
type HMACTokenManager struct {
	secret     []byte
	issuer     string
	accessTTL  time.Duration
	refreshTTL time.Duration
}

func NewHMACTokenManager(secret, issuer string, accessTTL, refreshTTL time.Duration) *HMACTokenManager {
	return &HMACTokenManager{
		secret:     []byte(secret),
		issuer:     issuer,
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
	}
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

type jwtClaims struct {
	Sub  string `json:"sub"` // user ID
	JTI  string `json:"jti"` // token ID
	Iss  string `json:"iss"`
	Type string `json:"typ"` // access | refresh
	Iat  int64  `json:"iat"`
	Exp  int64  `json:"exp"`
	Ver  int    `json:"ver"` // token_version at issue time
}

func (m *HMACTokenManager) IssueAccessToken(_ context.Context, userID uuid.UUID, version int) (string, time.Time, error) {
	return m.issue(userID, "access", m.accessTTL, version)
}

func (m *HMACTokenManager) IssueRefreshToken(_ context.Context, userID uuid.UUID, version int) (string, time.Time, error) {
	return m.issue(userID, "refresh", m.refreshTTL, version)
}

func (m *HMACTokenManager) issue(userID uuid.UUID, typ string, ttl time.Duration, version int) (string, time.Time, error) {
	now := time.Now()
	exp := now.Add(ttl)
	claims := jwtClaims{
		Sub:  userID.String(),
		JTI:  uuid.NewString(),
		Iss:  m.issuer,
		Type: typ,
		Iat:  now.Unix(),
		Exp:  exp.Unix(),
		Ver:  version,
	}

	header := jwtHeader{Alg: "HS256", Typ: "JWT"}
	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)

	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)
	sig := m.sign(signingInput)
	return signingInput + "." + sig, exp, nil
}

func (m *HMACTokenManager) Verify(_ context.Context, token string) (*ports.TokenClaims, error) {
	return m.verify(token, "access")
}

func (m *HMACTokenManager) VerifyRefresh(_ context.Context, token string) (*ports.TokenClaims, error) {
	return m.verify(token, "refresh")
}

func (m *HMACTokenManager) verify(token, wantType string) (*ports.TokenClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errInvalidToken
	}
	signingInput := parts[0] + "." + parts[1]
	expected := m.sign(signingInput)
	if !hmac.Equal([]byte(parts[2]), []byte(expected)) {
		return nil, errInvalidToken
	}

	claimsJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errInvalidToken
	}
	var c jwtClaims
	if err := json.Unmarshal(claimsJSON, &c); err != nil {
		return nil, errInvalidToken
	}
	if c.Type != wantType {
		return nil, errInvalidToken
	}
	if c.Iss != m.issuer {
		return nil, errInvalidToken
	}
	if time.Now().Unix() >= c.Exp {
		return nil, errExpiredToken
	}
	uid, err := uuid.Parse(c.Sub)
	if err != nil {
		return nil, errInvalidToken
	}

	return &ports.TokenClaims{
		UserID:    uid,
		TokenID:   c.JTI,
		Issuer:    c.Iss,
		IssuedAt:  time.Unix(c.Iat, 0),
		ExpiresAt: time.Unix(c.Exp, 0),
		Version:   c.Ver,
	}, nil
}

func (m *HMACTokenManager) sign(input string) string {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(input))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Ensure interface compliance.
var _ ports.TokenManager = (*HMACTokenManager)(nil)
