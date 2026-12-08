package httpguard

import (
	"bytes"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Laisky/go-chaining"
	glog "github.com/Laisky/go-utils/v7/log"
	"github.com/golang-jwt/jwt/v5"
	"github.com/valyala/fasthttp"
)

// Auth authenticates the legacy cookie or basic-auth header and applies the
// configured per-user method and URL-prefix permissions.
type Auth struct {
	secret []byte
	users  map[string]configuredUser
}

type configuredUser struct {
	Username    string              `mapstructure:"username"`
	Password    *string             `mapstructure:"password"`
	Permissions map[string][]string `mapstructure:"permissions"`
}

// NewAuth reads the configured users and prepares an authenticator with the
// supplied HS512 secret. Invalid startup settings are fatal.
func NewAuth(secret string) *Auth {
	if secret == "" {
		glog.Shared.Panic("initialize auth: secret must not be empty")
	}

	var configured []configuredUser
	if err := Settings.UnmarshalKey("users", &configured); err != nil {
		glog.Shared.Panic("initialize auth: invalid users configuration")
	}

	users := make(map[string]configuredUser, len(configured))
	for _, user := range configured {
		// The original config lookup used the first occurrence of a username.
		if _, exists := users[user.Username]; !exists {
			users[user.Username] = user
		}
	}

	return &Auth{secret: []byte(secret), users: users}
}

// Entrypoint rejects unauthenticated or unauthorized requests before forwarding.
func (a *Auth) Entrypoint(c *chaining.Chain) (interface{}, error) {
	ctx := c.GetVal().(*CtxMeta)
	user, err := a.loadUserInfo(ctx)
	if err != nil {
		ctx.Ctx.Response.SetStatusCode(fasthttp.StatusForbidden)
		return nil, fmt.Errorf("authenticate request: %w", err)
	}

	configured, ok := a.users[user.username]
	if !ok || !a.validateMethodAndPath(string(ctx.Ctx.Method()), string(ctx.Ctx.Path()), configured.Permissions) {
		ctx.Ctx.Response.SetStatusCode(fasthttp.StatusForbidden)
		return nil, errors.New("request is not allowed for this user")
	}

	ctx.Meta[Username] = user.username
	ctx.Meta[ExpiresAt] = user.expires
	return ctx, nil
}

type userInfo struct {
	username string
	expires  time.Time
}

func (a *Auth) loadUserInfo(ctx *CtxMeta) (*userInfo, error) {
	if token := ctx.Ctx.Request.Header.Cookie("token"); len(token) > 0 {
		return a.validateToken(string(token))
	}

	header := string(ctx.Ctx.Request.Header.Peek("Authorization"))
	scheme, value, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Basic") {
		return nil, errors.New("basic authentication credentials are missing")
	}
	payload, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, errors.New("invalid basic authentication encoding")
	}
	username, password, ok := bytes.Cut(payload, []byte(":"))
	if !ok {
		return nil, errors.New("invalid basic authentication fields")
	}
	user, ok := a.users[string(username)]
	if !ok || user.Password == nil || subtle.ConstantTimeCompare(password, []byte(*user.Password)) != 1 {
		return nil, errors.New("basic authentication rejected")
	}

	return &userInfo{username: user.Username}, nil
}

func (a *Auth) validateToken(raw string) (*userInfo, error) {
	claims := jwt.MapClaims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) {
		return a.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS512.Alg()}), jwt.WithJSONNumber())
	if err != nil || !token.Valid {
		return nil, errors.New("token verification failed")
	}

	user, exists := claims["uid"]
	if !exists {
		user = claims["username"]
	}
	username, ok := user.(string)
	if !ok || username == "" {
		return nil, errors.New("token user is missing or invalid")
	}

	expiry, err := claims.GetExpirationTime()
	if err != nil {
		return nil, errors.New("token expiration is invalid")
	}
	if expiry != nil {
		return &userInfo{username: username, expires: expiry.Time.UTC()}, nil
	}

	if _, exists := claims["exp"]; exists {
		return nil, errors.New("token expiration is invalid")
	}
	legacy, ok := claims["expires_at"].(string)
	if !ok {
		return nil, errors.New("token expiration is missing")
	}
	expires, err := time.Parse(time.RFC3339, legacy)
	if err != nil || !expires.After(time.Now()) {
		return nil, errors.New("legacy token expiration is invalid or has passed")
	}

	return &userInfo{username: username, expires: expires}, nil
}

func (_ *Auth) validateMethodAndPath(method, path string, permissions map[string][]string) bool {
	for allowedMethod, prefixes := range permissions {
		if strings.EqualFold(allowedMethod, method) {
			for _, prefix := range prefixes {
				if strings.HasPrefix(path, prefix) {
					return true
				}
			}
		}
	}
	return false
}
