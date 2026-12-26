package codex

import (
	"encoding/json"
	"strings"
)

type Question struct {
	boolean  bool
	ID       string   `json:"id"`
	Header   string   `json:"header"`
	Question string   `json:"question"`
	Secret   bool     `json:"isSecret"`
	Options  []Choice `json:"options"`
}
type Choice struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

func answers(questions []Question, values []string) (M, error) {
	if len(values) != len(questions) || len(values) == 0 {
		return nil, ErrStale
	}
	result := M{}
	for i, q := range questions {
		if q.Secret || q.ID == "" || result[q.ID] != nil || len(values[i]) > 4000 || strings.TrimSpace(values[i]) == "" {
			return nil, ErrStale
		}
		result[q.ID] = M{"answers": []string{values[i]}}
	}
	return M{"answers": result}, nil
}

type Change struct {
	Path string `json:"path"`
	Diff string `json:"diff"`
	Kind struct {
		Type string `json:"type"`
		Move string `json:"move_path"`
	} `json:"kind"`
}

// Bind the one-time approval to the exact set of changes shown on the phone.
func (q Approval) patch(st State) string {
	for _, turn := range st.Turns {
		if q.turn != turn.ID {
			continue
		}
		for _, item := range turn.Items {
			if item.ID != q.item || item.Type != "fileChange" || len(item.Changes) == 0 {
				continue
			}
			var out strings.Builder
			for _, c := range item.Changes {
				if c.Path == "" || !safeText(c.Path) || !safeText(c.Kind.Move) || c.Diff == "" || (c.Kind.Type != "add" && c.Kind.Type != "update" && c.Kind.Type != "delete") {
					return ""
				}
				out.WriteString(c.Kind.Type + " " + c.Path)
				if c.Kind.Move != "" {
					out.WriteString(" → " + c.Kind.Move)
				}
				out.WriteString("\n" + c.Diff + "\n")
			}
			return out.String()
		}
	}
	return ""
}

func (s *Session) requestInput(ev Message, turn string, questions []Question) {
	if (!s.writable && !s.joining) || len(ev.ID) == 0 || turn == "" || len(questions) == 0 {
		return
	}
	for _, q := range questions {
		if q.Secret || q.ID == "" || q.Question == "" {
			return
		}
	}
	s.approvals[string(ev.ID)] = Approval{Type: "input", Questions: questions, Key: RandomKey(), request: ev.ID, turn: turn}
}
func (c *Client) reply(id json.RawMessage, result M) error {
	return c.send(M{"id": id, "result": result})
}
