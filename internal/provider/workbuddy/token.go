package workbuddy

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/relaypool/relaypool/internal/provider"
)

// 12153 wraps several different issuer failures. Keep only a fixed category,
// never the issuer's text, identifiers, or copies of submitted credentials.
func renewalDenial(status int, raw string) *provider.Failure {
	code, message, _, _ := decodeUpstreamError(raw)
	var details struct {
		Error       json.RawMessage `json:"error"`
		Description string          `json:"error_description"`
	}
	_ = json.Unmarshal([]byte(raw), &details)
	var oauthError string
	if json.Unmarshal(details.Error, &oauthError) != nil && len(details.Error) != 0 {
		var nested struct {
			Description string `json:"error_description"`
		}
		_ = json.Unmarshal(details.Error, &nested)
		oauthError = nested.Description
	}
	message = strings.Join([]string{message, oauthError, details.Description}, " ")
	if code != "12153" && !containsAny(message, textSessionDead) {
		return nil
	}
	f := newFailure(status, "auth", "12153", "WorkBuddy 拒绝续期，未说明具体原因", nil)
	switch {
	case containsAny(message, "refresh token revoked", "refresh token has been revoked", "refresh token is revoked"):
		f.Type, f.Message = "refresh_revoked", "WorkBuddy 已撤销刷新令牌"
	case containsAny(message, textSessionDead):
		f.Type, f.Message = "session_missing", "WorkBuddy 找不到原登录会话"
	case containsAny(message, "token format error", "malformed token"):
		f.Type, f.Message = "token_format", "WorkBuddy 返回令牌格式错误"
	case containsAny(message, "refresh token expired", "refresh token has expired"):
		f.Type, f.Message = "refresh_expired", "WorkBuddy 报告刷新令牌已过期"
	case containsAny(message, "token is not active", "token not active"):
		f.Type, f.Message = "token_inactive", "WorkBuddy 报告令牌未激活或已失效"
	case containsAny(message, "invalid_grant"):
		f.Type, f.Message = "invalid_grant", "WorkBuddy 拒绝当前授权"
	default:
		f.Type = "refresh_12153"
	}
	return f
}

// Unverified claims are only time hints. They never choose a server, identify
// an account, grant access or disallow a refresh.
func jwtExpiryHint(token string) int64 {
	_, rest, ok := strings.Cut(token, ".")
	if !ok {
		return 0
	}
	payload, signature, ok := strings.Cut(rest, ".")
	if !ok || len(payload) > 64<<10 || strings.Contains(signature, ".") {
		return 0
	}
	b, err := base64.RawURLEncoding.DecodeString(payload)
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err != nil || json.Unmarshal(b, &claims) != nil || claims.Exp <= 0 || claims.Exp > 253402300799 {
		return 0
	}
	return claims.Exp
}

// decodeTokenData is shared by login and refresh so expiry conventions cannot
// drift. Errors deliberately omit upstream values, which may contain secrets.
func decodeTokenData(data []byte, now time.Time) (Credential, error) {
	token, err := DecodeCredential(data)
	if err != nil {
		return Credential{}, fmt.Errorf("WorkBuddy 令牌响应缺少有效登录态")
	}
	var expiry struct {
		ExpiresIn      int64 `json:"expiresIn"`
		ExpiresInSnake int64 `json:"expires_in"`
		RefreshIn      int64 `json:"refreshExpiresIn"`
		RefreshInSnake int64 `json:"refresh_expires_in"`
		CreatedAt      int64 `json:"created_at"`
		CreatedAtCamel int64 `json:"createdAt"`
	}
	if json.Unmarshal(data, &expiry) != nil {
		return Credential{}, fmt.Errorf("WorkBuddy 令牌有效期格式无效")
	}
	if token.ExpiresAt < 0 {
		return Credential{}, fmt.Errorf("WorkBuddy 令牌有效期无效")
	}
	if token.ExpiresAt > 0 {
		token.ExpiresAt = token.Expiry().Unix()
	}
	created := firstNonZero(expiry.CreatedAtCamel, expiry.CreatedAt)
	if created > 1e12 {
		created /= 1000
	}
	if created <= 0 {
		created = now.Unix()
	}
	if token.ExpiresAt == 0 {
		seconds := firstNonZero(expiry.ExpiresIn, expiry.ExpiresInSnake)
		if seconds < 0 || seconds > 366*24*60*60 {
			return Credential{}, fmt.Errorf("WorkBuddy 令牌有效期无效")
		}
		if seconds > 0 {
			token.ExpiresAt = created + seconds
		} else {
			token.ExpiresAt = jwtExpiryHint(token.AccessToken)
		}
	}
	if token.RefreshExpiresAt > 1e12 {
		token.RefreshExpiresAt /= 1000
	}
	if token.RefreshExpiresAt <= 0 {
		if seconds := firstNonZero(expiry.RefreshIn, expiry.RefreshInSnake); seconds > 0 && seconds <= 366*24*60*60 {
			token.RefreshExpiresAt = created + seconds
		} else {
			token.RefreshExpiresAt = jwtExpiryHint(token.RefreshToken)
		}
	}
	return token, nil
}

func decodeRefreshResponse(raw []byte, now time.Time) (Credential, error) {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return Credential{}, fmt.Errorf("WorkBuddy 续期响应格式无效")
	}
	if codeRaw, ok := obj["code"]; ok {
		if string(codeRaw) != "0" {
			if f := renewalDenial(200, string(raw)); f != nil {
				return Credential{}, f
			}
		}
		var code *int
		if json.Unmarshal(codeRaw, &code) != nil || code == nil {
			return Credential{}, fmt.Errorf("WorkBuddy 续期响应状态无效")
		}
		if *code != 0 {
			return Credential{}, newFailure(200, "auth", fmt.Sprint(*code), "WorkBuddy 续期未获允许，请检查登录状态", nil)
		}
		if data, ok := obj["data"]; ok {
			return decodeTokenData(data, now)
		}
	}
	return decodeTokenData(raw, now)
}
