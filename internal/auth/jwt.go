package auth

import (
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hyunbridge/website/backend/internal/config"
	"github.com/hyunbridge/website/backend/internal/store"
)

type TokenService struct {
	cfg config.Config
}

type AccessToken struct {
	AccessToken string `json:"accessToken"`
	ExpiresIn   int64  `json:"expiresIn"`
}

type AdminClaims struct {
	Role     string `json:"role"`
	Email    string `json:"email,omitempty"`
	Username string `json:"username,omitempty"`
	Name     string `json:"name,omitempty"`
	jwt.RegisteredClaims
}

func NewTokenService(cfg config.Config) TokenService {
	return TokenService{cfg: cfg}
}

func (ts TokenService) IssueAdminToken(profile store.AdminProfile) (AccessToken, error) {
	if ts.cfg.JWTSecret == "" {
		return AccessToken{}, errors.New("jwt secret is not configured")
	}
	subject := strings.TrimSpace(profile.ID)
	if subject == "" {
		return AccessToken{}, errors.New("admin profile id is required")
	}

	now := time.Now().UTC()
	expiresAt := now.Add(ts.cfg.AccessTokenTTL)

	claims := AdminClaims{
		Role:     "admin",
		Email:    strings.TrimSpace(profile.Email),
		Username: strings.TrimSpace(profile.Username),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   subject,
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
		return AccessToken{}, err
	}

	return AccessToken{
		AccessToken: signedToken,
		ExpiresIn:   int64(ts.cfg.AccessTokenTTL / time.Second),
	}, nil
}

func ParseAdminToken(cfg config.Config, tokenString string) (AdminClaims, error) {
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
	if strings.TrimSpace(claims.Role) != "admin" || strings.TrimSpace(claims.Subject) == "" {
		return AdminClaims{}, errors.New("unauthorized")
	}

	return claims, nil
}
