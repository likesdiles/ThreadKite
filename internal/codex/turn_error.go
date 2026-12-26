package codex

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Only the public explanation is rendered as plain text. Never forward
// structured provider responses, headers or continuation instructions.
type TurnError struct {
	Message  string `json:"message"`
	Retrying bool   `json:"retrying,omitempty"`
	Hint     string `json:"hint,omitempty"`
}

// Only explicit RPC rejections can be distinguished from lost replies.
type requestRejection string

func (r requestRejection) Error() string           { return string(r) }
func (r requestRejection) RejectionReason() string { return string(r) }

var (
	errorURL   = regexp.MustCompile(`(?i)(https?|wss?)://[^\s<>"']+`)
	errorCred  = regexp.MustCompile(`(?i)\b(?:authorization|cookie|set-cookie|password|passwd|access[_-]?token|refresh[_-]?token|token|secret|(?:[a-z0-9_-]*api[_-]?)?key|signature)["']?\s*[:=]\s*[^\r\n]+`)
	errorToken = regexp.MustCompile(`(?i)\b(?:bearer\s+\S+|(?:ctx7sk-|sk-|gh[pousr]_|github_pat_|xox[baprs]-)[a-z0-9_.-]+|[a-z0-9_-]{40,})`)
)

func (e *TurnError) UnmarshalJSON(raw []byte) error {
	var data struct {
		Message, AdditionalDetails string
		CodexErrorInfo             json.RawMessage
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		if json.Unmarshal(raw, &data.Message) != nil {
			return nil
		}
	}
	msg := strings.TrimSpace(data.Message)
	if msg == "" {
		msg = strings.TrimSpace(data.AdditionalDetails)
	}
	e.Message = cleanIssue(msg)
	e.Hint = issueHint(data.CodexErrorInfo)
	return nil
}

// Only allowlisted classifications and numeric upstream statuses are
// exposed. Never infer error types from text supplied by a model.
func issueHint(raw json.RawMessage) string {
	var code string
	if json.Unmarshal(raw, &code) == nil {
		switch code {
		case "contextWindowExceeded":
			return "上下文已满。请压缩对话或新建会话。"
		case "usageLimitExceeded", "apiKeySpendLimitExceeded", "projectSpendLimitExceeded", "organizationSpendLimitExceeded", "gatewaySpendLimitExceeded", "sessionBudgetExceeded":
			return "已达到使用上限。请检查模型服务的额度或预算。"
		case "unauthorized":
			return "请在工作电脑检查 Codex 登录状态或 API 密钥。"
		case "serverOverloaded", "rateLimitExceeded":
			return "模型服务繁忙或已限流，请稍后再试。"
		case "modelNotFound":
			return "请检查当前模型名称和服务商支持的模型。"
		}
		return ""
	}
	var variants map[string]struct{ HTTPStatusCode int }
	if json.Unmarshal(raw, &variants) != nil || len(variants) != 1 {
		return ""
	}
	for key, v := range variants {
		switch key {
		case "httpConnectionFailed", "responseStreamConnectionFailed", "responseStreamDisconnected", "responseTooManyFailedAttempts":
			switch v.HTTPStatusCode {
			case 401:
				return "HTTP 401 · 请在工作电脑检查登录状态或 API 密钥。"
			case 403:
				return "HTTP 403 · 请检查账号和模型访问权限。"
			case 429:
				return "HTTP 429 · 服务限流，请检查请求频率或可用额度。"
			}
			if v.HTTPStatusCode >= 500 && v.HTTPStatusCode < 600 {
				return fmt.Sprintf("HTTP %d · 模型服务或中转站暂时异常。", v.HTTPStatusCode)
			}
			if v.HTTPStatusCode >= 400 && v.HTTPStatusCode < 500 {
				return fmt.Sprintf("HTTP %d · 请检查请求参数和模型服务配置。", v.HTTPStatusCode)
			}
			return "请检查工作电脑与模型服务之间的网络连接。"
		}
	}
	return ""
}

func cleanIssue(msg string) string {
	msg = strings.Map(func(r rune) rune {
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return ' '
		}
		return r
	}, excerpt(msg, 4096))
	msg = errorURL.ReplaceAllString(msg, "[地址已隐藏]")
	msg = errorCred.ReplaceAllString(msg, "[凭据已隐藏]")
	return excerpt(errorToken.ReplaceAllString(msg, "[凭据已隐藏]"), 1600)
}
