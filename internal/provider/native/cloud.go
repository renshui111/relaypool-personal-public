package native

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/relaypool/relaypool/internal/provider"
)

var cloudPart = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

const googleToken = "https://oauth2.googleapis.com/token"

func vertexKey(raw string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(raw))
	if block != nil {
		if parsed, e := x509.ParsePKCS8PrivateKey(block.Bytes); e == nil {
			if k, ok := parsed.(*rsa.PrivateKey); ok && k.N.BitLen() >= 2048 {
				return k, nil
			}
		}
	}
	return nil, fmt.Errorf("服务账号需使用有效的 PKCS8 RSA 私钥")
}
func cloudFields(family string, input map[string]any, fields map[string]string) error {
	mode := fields["mode"]
	if family == "gemini" && str(input, "type") == "service_account" {
		mode = "vertex"
		fields["mode"] = mode
	}
	if mode != "bedrock" && mode != "vertex" {
		return nil
	}
	region := str(input, "location")
	if !cloudPart.MatchString(region) || str(input, "base_url") != "" {
		return fmt.Errorf("请填写云服务 location，不能覆盖官方地址")
	}
	if family == "claude" && mode == "bedrock" {
		id, secret, session := str(input, "aws_access_key_id"), str(input, "aws_secret_access_key"), str(input, "aws_session_token")
		if fields["access_token"] != "" || fields["refresh_token"] != "" || strings.ContainsAny(id+secret+session, "\r\n\x00") || (fields["api_key"] != "" && (id+secret+session) != "") || (fields["api_key"] == "" && (id == "" || secret == "")) {
			return fmt.Errorf("Bedrock 需要单独的 API Key 或 IAM 密钥对")
		}
		fields["location"] = region
		fields["aws_access_key_id"], fields["aws_secret_access_key"], fields["aws_session_token"] = id, secret, session
		fields["base_url"] = "https://bedrock-runtime." + region + ".amazonaws.com/anthropic/v1"
		return nil
	}
	email := str(input, "client_email")
	project := fields["project_id"]
	if family != "gemini" || mode != "vertex" || !cloudPart.MatchString(project) || !strings.HasSuffix(email, ".gserviceaccount.com") || strings.ContainsAny(email, "\r\n ") || fields["api_key"] != "" || fields["access_token"] != "" || fields["refresh_token"] != "" {
		return fmt.Errorf("Vertex 需要服务账号 JSON、project_id 和 location")
	}
	if _, err := vertexKey(str(input, "private_key")); err != nil {
		return err
	}
	host := region + "-aiplatform.googleapis.com"
	if region == "global" {
		host = "aiplatform.googleapis.com"
	}
	fields["base_url"] = "https://" + host + "/v1/projects/" + project + "/locations/" + region + "/publishers/google"
	fields["client_email"] = email
	return nil
}

// Sign only a Google cloud access assertion. Imported token_uri is never a destination.
func (c *Client) vertexToken(ctx context.Context, cred provider.Credential) (string, error) {
	var input map[string]any
	if json.Unmarshal(cred.Raw, &input) != nil {
		return "", provider.ErrNotReady
	}
	k, err := vertexKey(str(input, "private_key"))
	if err != nil {
		return "", err
	}
	now := time.Now().Unix()
	enc := base64.RawURLEncoding.EncodeToString
	assertion := enc([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc(marshal(map[string]any{"iss": cred.Field("client_email"), "scope": "https://www.googleapis.com/auth/cloud-platform", "aud": googleToken, "iat": now, "exp": now + 3600}))
	hash := sha256.Sum256([]byte(assertion))
	signature, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, hash[:])
	if err != nil {
		return "", provider.ErrNotReady
	}
	values := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion + "." + enc(signature)}}
	request, err := http.NewRequestWithContext(ctx, "POST", googleToken, strings.NewReader(values.Encode()))
	if err != nil {
		return "", provider.ErrNotReady
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := *c.http
	client.Timeout = 20 * time.Second
	res, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("无法访问 Google 授权服务")
	}
	var reply struct {
		Token string `json:"access_token"`
	}
	if decodeResponse(res, &reply) != nil || res.StatusCode != 200 || reply.Token == "" {
		return "", fmt.Errorf("Google 服务账号授权失败")
	}
	return reply.Token, nil
}
func signBedrock(ctx context.Context, cred provider.Credential, r *http.Request, body []byte) error {
	region := cred.Field("location")
	if r.URL.Scheme != "https" || r.URL.Host != "bedrock-runtime."+region+".amazonaws.com" || r.URL.Path != "/anthropic/v1/messages" || r.URL.RawQuery != "" {
		return fmt.Errorf("Bedrock 仅允许官方 Messages 接口")
	}
	key := aws.Credentials{AccessKeyID: cred.Field("aws_access_key_id"), SecretAccessKey: cred.Field("aws_secret_access_key"), SessionToken: cred.Field("aws_session_token")}
	sum := sha256.Sum256(body)
	return v4.NewSigner().SignHTTP(ctx, key, r, fmt.Sprintf("%x", sum), "bedrock", region, time.Now())
}
