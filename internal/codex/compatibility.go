package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"time"
)

// Probe read-only method shapes instead of trusting a desktop version number.
// Never return the user agent, account, filesystem paths or actual threads.
type Compatibility struct {
	Version string `json:"version,omitempty"`
	Loaded  bool   `json:"loaded"`
	History bool   `json:"history"`
	Models  bool   `json:"models"`
	Account bool   `json:"account"`
}

var versionPattern = regexp.MustCompile(`(?:^|[ /])([0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,5}(?:-(?:alpha|beta|rc)(?:\.[0-9]+)*)?)\b`)

func serverVersion(raw json.RawMessage) string {
	var v struct{ UserAgent string }
	if json.Unmarshal(raw, &v) == nil {
		if match := versionPattern.FindStringSubmatch(v.UserAgent); len(match) == 2 {
			return match[1]
		}
	}
	return ""
}
func (c *Client) Compatibility(ctx context.Context) Compatibility {
	c.compatMu.Lock()
	defer c.compatMu.Unlock()
	if time.Since(c.checked) < time.Minute {
		return c.compat
	}
	ctx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
	defer cancel()
	result := Compatibility{Version: c.version}
	probe := func(method string) bool {
		if ctx.Err() != nil {
			return false
		}
		step, stop := context.WithTimeout(ctx, time.Second)
		defer stop()
		raw, err := c.Call(step, method, M{"limit": 1})
		var page struct{ Data []json.RawMessage }
		if err != nil || json.Unmarshal(raw, &page) != nil || page.Data == nil {
			return false
		}
		for _, item := range page.Data {
			var id string
			if method == "thread/loaded/list" {
				if json.Unmarshal(item, &id) != nil {
					return false
				}
			} else {
				var obj struct{ ID string }
				if json.Unmarshal(item, &obj) != nil {
					return false
				}
				id = obj.ID
			}
			if id == "" {
				return false
			}
		}
		return true
	}
	result.Loaded = probe("thread/loaded/list")
	result.History = probe("thread/list")
	result.Models = probe("model/list")
	if ctx.Err() == nil {
		result.Account = c.AccountMode(ctx) != AccountUnknown
	}
	if ctx.Err() == nil {
		c.compat = result
		c.checked = time.Now()
	}
	return result
}
func (v Compatibility) Report() error {
	if v.Version == "" {
		v.Version = "未报告"
	}
	status := func(ok bool) string {
		if ok {
			return "通过"
		}
		return "请检查"
	}
	fmt.Printf("Codex 接口兼容性 · 版本 %s · 已加载会话 %s · 历史 %s · 模型 %s · 认证 %s\n", v.Version, status(v.Loaded), status(v.History), status(v.Models), status(v.Account))
	if !v.Loaded || !v.History {
		return fmt.Errorf("当前服务的会话接口不可用，请检查 Codex 版本及共享地址，保留原会话后重新启用共享")
	}
	if !v.Models || !v.Account {
		fmt.Println("部分可选接口不可用，可继续使用电脑端默认模型")
	}
	return nil
}
