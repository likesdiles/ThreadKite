package codex

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Decode the public fields of each item separately. For example the reasoning
// content array is not a user input array and must never be exposed as one.
func (i *Item) UnmarshalJSON(raw []byte) error {
	var head struct{ Type, ID string }
	if err := json.Unmarshal(raw, &head); err != nil {
		return err
	}
	*i = Item{ID: head.ID, Type: head.Type}
	switch head.Type {
	case "userMessage", "agentMessage":
		return i.message(raw)
	case "commandExecution", "fileChange", "plan":
		type plain Item
		return json.Unmarshal(raw, (*plain)(i))
	case "reasoning":
		var r struct{ Summary []string }
		if json.Unmarshal(raw, &r) == nil && len(r.Summary) > 0 {
			i.Label = "思考摘要"
			i.Text = strings.Join(r.Summary, "\n")
		}
	default:
		var v struct{ Server, Tool, Query, Status, Kind, Review, Path string }
		if json.Unmarshal(raw, &v) != nil {
			return nil
		}
		switch head.Type {
		case "mcpToolCall":
			i.Label = "MCP 工具"
			i.Text = v.Server + " · " + v.Tool
			var detail struct{ Error *TurnError }
			if json.Unmarshal(raw, &detail) == nil && detail.Error != nil && detail.Error.Message != "" {
				i.Text += "\n" + detail.Error.Message
			}
		case "dynamicToolCall":
			i.Label = "扩展工具"
			i.Text = v.Tool
		case "webSearch":
			i.Label = "网页搜索"
			i.Text = v.Query
		case "collabAgentToolCall":
			i.Label = "协作任务"
			i.Text = v.Tool
		case "subAgentActivity":
			i.Label = "子任务"
			i.Text = v.Kind
		case "imageView":
			i.Label = "查看图片"
			i.Text = v.Path
		case "imageGeneration":
			i.Label = "生成图片"
		case "enteredReviewMode", "exitedReviewMode":
			i.Label = "代码审查"
			i.Text = v.Review
		case "contextCompaction":
			i.Label = "已压缩上下文"
		case "sleep":
			i.Label = "等待中"
		case "hookPrompt":
			i.Label = "已收到钩子指令"
		case "functionCallOutput":
			i.Label = "工具结果"
		default:
			i.Label = "其他活动"
			i.Text = "请在电脑端查看详情。"
		}
		i.Status = v.Status
		if head.Type == "mcpToolCall" && bytes.Contains(raw, []byte(`"image"`)) || head.Type == "dynamicToolCall" && bytes.Contains(raw, []byte(`"inputImage"`)) ||
			head.Type == "functionCallOutput" && bytes.Contains(raw, []byte(`"input_image"`)) {
			i.ToolImages = len(toolImages(raw))
		}
	}
	return nil
}

type PlanStep struct {
	Step   string `json:"step"`
	Status string `json:"status"`
}
