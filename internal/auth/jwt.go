// Package auth provides JWT token creation, validation, and parsing for admin
// authentication with support for access and refresh token rotation.
package auth

import (
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hyunbridge/website/backend/internal/config"
	internalid "github.com/hyunbridge/website/backend/internal/id"
	"github.com/hyunbridge/website/backend/internal/store"
)

type TokenService struct {
	cfg config.Config
	now func() time.Time
}

type AccessToken struct {
	AccessToken string `json:"accessToken"`
	ExpiresIn   int64  `json:"expiresIn"`
}

type TokenPair struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresIn    int64  `json:"expiresIn"`
}

type AdminClaims struct {
	Role      string `json:"role"`
	Email     string `json:"email,omitempty"`
	Username  string `json:"username,omitempty"`
	Name      string `json:"name,omitempty"`
	TokenType string `json:"token_type,omitempty"`
	jwt.RegisteredClaims
}

const (
	tokenTypeAccess  = "access"
	tokenTypeRefresh = "refresh"
)

func NewTokenService(cfg config.Config) TokenService {
	return TokenService{cfg: cfg, now: time.Now}
}

// NewTokenServiceWithClock returns a TokenService using the provided clock
// function, useful for deterministic testing.
func NewTokenServiceWithClock(cfg config.Config, clock func() time.Time) TokenService {
	return TokenService{cfg: cfg, now: clock}
}

func (ts TokenService) IssueAdminToken(profile store.AdminProfile) (AccessToken, error) {
	signedToken, err := ts.issueToken(profile, ts.cfg.AccessTokenTTL, tokenTypeAccess)
	if err != nil {
		return AccessToken{}, err
	}
	return AccessToken{
		AccessToken: signedToken,
		ExpiresIn:   int64(ts.cfg.AccessTokenTTL / time.Second),
	}, nil
}

func (ts TokenService) IssueTokenPair(profile store.AdminProfile) (TokenPair, error) {
	accessToken, err := ts.issueToken(profile, ts.cfg.AccessTokenTTL, tokenTypeAccess)
	if err != nil {
		return TokenPair{}, err
	}
	refreshToken, err := ts.issueToken(profile, ts.cfg.RefreshTokenTTL, tokenTypeRefresh)
	if err != nil {
		return TokenPair{}, err
	}
	return TokenPair{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(ts.cfg.AccessTokenTTL / time.Second),
	}, nil
}

func (ts TokenService) IssueRefreshToken(profile store.AdminProfile) (string, error) {
	return ts.issueToken(profile, ts.cfg.RefreshTokenTTL, tokenTypeRefresh)
}

func (ts TokenService) issueToken(profile store.AdminProfile, ttl time.Duration, tokenType string) (string, error) {
	if ts.cfg.JWTSecret == "" {
		return "", errors.New("jwt secret is not configured")
	}
	subject := strings.TrimSpace(profile.ID)
	if subject == "" {
		return "", errors.New("admin profile id is required")
	}

	nowFunc := ts.now
	if nowFunc == nil {
		nowFunc = time.Now
	}
	now := nowFunc().UTC()
	expiresAt := now.Add(ttl)

	claims := AdminClaims{
		Role:      "admin",
		Email:     strings.TrimSpace(profile.Email),
		Username:  strings.TrimSpace(profile.Username),
		TokenType: tokenType,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   subject,
			ID:        internalid.NewPersistentID(),
			Issuer:    ts.cfg.JWTIssuer,
			Audience:  jwt.ClaimStrings{ts.cfg.JWTAudience},
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	if profile.FullName != nil && strings.TrimSpace(*profile.FullName) != "" {
		claims.Name = strings.TrimSpace(*profile.FullName)
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)

	signedToken, err := token.SignedString([]byte(ts.cfg.JWTSecret))
	if err != nil {
		return "", err
	}

	return signedToken, nil
}

func ParseAdminToken(cfg config.Config, tokenString string) (AdminClaims, error) {
	claims, err := parseToken(cfg, tokenString)
	if err != nil {
		return AdminClaims{}, err
	}
	if strings.TrimSpace(claims.Role) != "admin" || strings.TrimSpace(claims.Subject) == "" {
		return AdminClaims{}, errors.New("unauthorized")
	}
	if claims.TokenType != "" && claims.TokenType != tokenTypeAccess {
		return AdminClaims{}, errors.New("unauthorized")
	}
	return claims, nil
}

func ParseRefreshToken(cfg config.Config, tokenString string) (AdminClaims, error) {
	claims, err := parseToken(cfg, tokenString)
	if err != nil {
		return AdminClaims{}, err
	}
	if strings.TrimSpace(claims.Role) != "admin" || strings.TrimSpace(claims.Subject) == "" {
		return AdminClaims{}, errors.New("unauthorized")
	}
	if claims.TokenType != tokenTypeRefresh {
		return AdminClaims{}, errors.New("unauthorized")
	}
	return claims, nil
}

func parseToken(cfg config.Config, tokenString string) (AdminClaims, error) {
	if strings.TrimSpace(cfg.JWTSecret) == "" {
		return AdminClaims{}, errors.New("unauthorized")
	}
	if strings.TrimSpace(tokenString) == "" {
		return AdminClaims{}, errors.New("unauthorized")
	}

	claims := AdminClaims{}
	token, err := jwt.ParseWithClaims(
		strings.TrimSpace(tokenString),
		&claims,
		func(token *jwt.Token) (any, error) {
			return []byte(cfg.JWTSecret), nil
		},
		jwt.WithAudience(cfg.JWTAudience),
		jwt.WithIssuer(cfg.JWTIssuer),
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
	)
	if err != nil || !token.Valid {
		return AdminClaims{}, errors.New("unauthorized")
	}

	return claims, nil
}
