package codex

import (
	"bytes"
	"encoding/json"
	"slices"
	"sort"
)

// Only a bounded form with explicit choices. URL, free text, secrets,
// optional fields and unrecognized constraints stay on the originating device.
func mcpForm(ev Message, turn string) (Approval, bool) {
	var p struct {
		ServerName, Message, Mode string
		RequestedSchema           json.RawMessage
	}
	if json.Unmarshal(ev.Params, &p) != nil || p.Mode != "form" || p.ServerName == "" || !safeText(p.ServerName) || p.Message == "" || len(p.Message) > 3000 {
		return Approval{}, false
	}
	var schema struct {
		Type       string
		Required   []string
		Properties map[string]struct {
			Type, Title, Description string
			Enum                     []string
		}
	}
	dec := json.NewDecoder(bytes.NewReader(p.RequestedSchema))
	dec.DisallowUnknownFields()
	if dec.Decode(&schema) != nil || schema.Type != "object" || len(schema.Required) == 0 || len(schema.Required) > 8 || len(schema.Required) != len(schema.Properties) {
		return Approval{}, false
	}
	q := Approval{Key: RandomKey(), Type: "mcp", Alternative: "decline", Reason: p.Message, Target: p.ServerName, turn: turn, request: ev.ID}
	sort.Strings(schema.Required)
	for i, name := range schema.Required {
		prop, ok := schema.Properties[name]
		if !ok || name == "" || !safeText(name) || i > 0 && schema.Required[i-1] == name {
			return Approval{}, false
		}
		v := Question{ID: name, Question: name, Header: name}
		if prop.Title != "" {
			v.Question += " · " + prop.Title
		}
		if prop.Description != "" {
			v.Question += "\n" + prop.Description
		}
		switch prop.Type {
		case "boolean":
			if len(prop.Enum) > 0 {
				return Approval{}, false
			}
			v.boolean = true
			v.Options = []Choice{{Label: "是"}, {Label: "否"}}
		case "string":
			if len(prop.Enum) == 0 || len(prop.Enum) > 20 {
				return Approval{}, false
			}
			for _, key := range prop.Enum {
				if !safeText(key) || len(key) > 240 || key == "" {
					return Approval{}, false
				}
				v.Options = append(v.Options, Choice{Label: key})
			}
		default:
			return Approval{}, false
		}
		q.Questions = append(q.Questions, v)
	}
	return q, true
}
func (q Approval) mcpReply(a Action) (M, error) {
	if a.Kind == "decline" {
		return M{"action": "decline"}, nil
	}
	if a.Kind != "answer" || len(a.Answers) != len(q.Questions) {
		return nil, ErrStale
	}
	result := M{}
	for i, f := range q.Questions {
		val := a.Answers[i]
		if !slices.ContainsFunc(f.Options, func(c Choice) bool { return val == c.Label }) {
			return nil, ErrStale
		}
		if f.boolean {
			result[f.ID] = val == "是"
		} else {
			result[f.ID] = val
		}
	}
	return M{"action": "accept", "content": result}, nil
}
