package codex

import (
	"context"
	"encoding/json"
	"time"
)

// AccountMode only describes default authentication. Owner-visible usage is
// a separate projection of the default Codex bucket, not a per-turn quota.
type AccountMode string

const (
	AccountUnknown  AccountMode = "unknown"
	AccountChatGPT  AccountMode = "chatgpt"
	AccountKey      AccountMode = "apiKey"
	AccountProvider AccountMode = "provider"
	AccountRequired AccountMode = "required"
)

func classifyAccount(raw json.RawMessage) AccountMode {
	var v struct {
		Account            *struct{ Type string }
		RequiresOpenAIAuth *bool
	}
	if json.Unmarshal(raw, &v) != nil || v.RequiresOpenAIAuth == nil {
		return AccountUnknown
	}
	if v.Account == nil {
		if *v.RequiresOpenAIAuth {
			return AccountRequired
		}
		return AccountProvider
	}
	switch v.Account.Type {
	case "chatgpt":
		return AccountChatGPT
	case "apiKey":
		return AccountKey
	case "amazonBedrock", "gcp":
		return AccountProvider
	}
	return AccountUnknown
}

func (c *Client) AccountMode(ctx context.Context) AccountMode {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := c.Call(ctx, "account/read", M{"refreshToken": false})
	if err != nil {
		return AccountUnknown
	}
	return classifyAccount(raw)
}

func (mode AccountMode) description() string {
	switch mode {
	case AccountChatGPT:
		return "ChatGPT 账号已登录"
	case AccountKey:
		return "使用 API Key"
	case AccountProvider:
		return "沿用电脑上的模型供应商配置"
	case AccountRequired:
		return "请在电脑端登录 Codex 或配置 API Key"
	}
	return "当前版本未返回可识别的认证状态"
}
