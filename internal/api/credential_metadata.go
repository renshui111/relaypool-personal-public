package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/relaypool/relaypool/internal/provider"
)

// 凭证类型以实际解码结果为准，避免把 API 密钥存成 OAuth、误导后续刷新流程。
func credentialAuthType(cred provider.Credential) string {
	if cred.Field("muse_mode") != "" {
		return "oauth"
	}
	if cred.Field("api_key") != "" || cred.Field("mode") == "bedrock" {
		return "api_key"
	}
	return "oauth"
}

func validateAuthType(value string, cred provider.Credential) error {
	if value != "" && value != credentialAuthType(cred) {
		return fmt.Errorf("凭证类型与实际内容不一致，请分别创建 API 或登录态账号")
	}
	return nil
}

// extractCredentialIdentity extracts sanitized, non-secret display metadata
// (remote UID, masked nickname/email, host-only domain, enterprise/project ID)
// from decoded credentials and raw JSON payloads without ever persisting tokens.
func extractCredentialIdentity(raw []byte, cred provider.Credential) (remoteUID, nickname, domain, enterpriseID string) {
	var root map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &root)
	}
	firstString := func(values ...string) string {
		for _, v := range values {
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		}
		return ""
	}
	jsonField := func(obj map[string]any, keys ...string) string {
		if obj == nil {
			return ""
		}
		for _, k := range keys {
			if rawVal, ok := obj[k]; ok {
				if s, isStr := rawVal.(string); isStr {
					if trimmed := strings.TrimSpace(s); trimmed != "" {
						return trimmed
					}
				}
			}
		}
		return ""
	}
	nestedMap := func(key string) map[string]any {
		if root == nil {
			return nil
		}
		if sub, ok := root[key].(map[string]any); ok {
			return sub
		}
		return nil
	}
	acctMap := nestedMap("account")
	authMap := nestedMap("auth")
	userMap := nestedMap("user")

	rawUID := firstString(
		cred.Field("uid"),
		cred.Field("user_id"),
		jsonField(root, "uid", "user_id"),
		jsonField(acctMap, "uid", "user_id"),
		jsonField(userMap, "id", "uid"),
	)
	if rawUID != "adapter-placeholder" {
		remoteUID = sanitizeMetaField(rawUID, 96, true)
	}

	rawNickname := firstString(
		cred.Field("nickname"),
		cred.Field("email"),
		cred.Field("username"),
		jsonField(root, "nickname", "email", "username"),
		jsonField(acctMap, "nickname", "name", "email"),
		jsonField(userMap, "email", "name", "nickname"),
	)
	nickname = maskIdentityLabel(rawNickname)

	rawDomain := firstString(
		cred.Field("domain"),
		cred.Field("base_url"),
		cred.Field("model_base_url"),
		cred.Field("referer_origin"),
		jsonField(root, "domain", "base_url", "model_base_url", "referer_origin"),
		jsonField(authMap, "domain", "base_url"),
	)
	domain = sanitizeHostOnly(rawDomain)

	rawEnterprise := firstString(
		cred.Field("enterprise_id"),
		cred.Field("project_id"),
		cred.Field("organization_id"),
		jsonField(root, "enterprise_id", "project_id", "organization_id"),
		jsonField(authMap, "enterprise_id", "project_id", "organization_id"),
	)
	enterpriseID = sanitizeMetaField(rawEnterprise, 96, true)
	return remoteUID, nickname, domain, enterpriseID
}

func sanitizeMetaField(s string, maxRunes int, rejectTokenLike bool) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "\r\n\x00") {
		return ""
	}
	if rejectTokenLike {
		if len(s) > 128 {
			return ""
		}
		lower := strings.ToLower(s)
		for _, prefix := range []string{"sk-", "eyj", "bearer ", "drt-", "ak-", "ghp_", "xox"} {
			if strings.HasPrefix(lower, prefix) {
				return ""
			}
		}
		if len(s) >= 40 && !strings.ContainsAny(s, " @.") && isASCIIOnly(s) {
			return ""
		}
	}
	runes := []rune(s)
	if len(runes) > maxRunes && maxRunes > 0 {
		return string(runes[:maxRunes])
	}
	return s
}

func isASCIIOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func maskIdentityLabel(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "\r\n\x00") {
		return ""
	}
	if local, host, ok := strings.Cut(s, "@"); ok && host != "" {
		cleanHost := sanitizeHostOnly(host)
		if cleanHost == "" {
			return ""
		}
		localRunes := []rune(strings.TrimSpace(local))
		prefix := string(localRunes)
		if len(localRunes) > 2 {
			prefix = string(localRunes[:2])
		} else if len(localRunes) == 0 {
			prefix = "*"
		}
		return sanitizeMetaField(prefix+"***@"+cleanHost, 96, false)
	}
	return sanitizeMetaField(s, 64, true)
}

func sanitizeHostOnly(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, "\r\n\x00") {
		return ""
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return ""
		}
		s = u.Host
	} else {
		if hostPart, _, ok := strings.Cut(s, "/"); ok {
			s = hostPart
		}
		if hostPart, _, ok := strings.Cut(s, "?"); ok {
			s = hostPart
		}
		if strings.ContainsAny(s, "@ ") {
			return ""
		}
	}
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) > 128 {
		return ""
	}
	return s
}
