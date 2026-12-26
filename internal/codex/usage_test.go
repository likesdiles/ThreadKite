package codex

import (
	"context"
	"encoding/json"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUsageProjection(t *testing.T) {
	now := time.Unix(1800000000, 0)
	raw := json.RawMessage(`{"accountId":"private","ordinaryUsageAllowed":false,"rateLimits":{"primary":{"usedPercent":98,"windowDurationMins":300}},
    "rateLimitsByLimitId":{"other":{"primary":{"usedPercent":1,"windowDurationMins":300}},
    "codex":{"limitId":"codex","planType":"plus","credits":{"balance":"12.50"},"limitName":"private","primary":{"usedPercent":63,"windowDurationMins":10080,"resetsAt":1800086400000},"secondary":{"usedPercent":0,"windowDurationMins":300,"resetsAt":1800003600}}},
    "rateLimitUpsell":{"url":"https://private"}}`)
	v, _ := parseUsage(raw, "", now)
	if v.Checked != now.Unix() || v.Plan != "Plus" || v.Credits != "12.50" || v.Five == nil || v.Week == nil || *v.Five != (UsageWindow{100, 1800003600}) || *v.Week != (UsageWindow{37, 1800086400}) || v.Allowed == nil || *v.Allowed {
		t.Fatal(v)
	}
	wire, _ := json.Marshal(v)
	if strings.Contains(string(wire), "private") {
		t.Fatal("leaked raw account details")
	}
	v, _ = parseUsage(json.RawMessage(`{"rateLimits":{"primary":{"usedPercent":100,"windowDurationMins":300},"secondary":{"usedPercent":12,"windowDurationMins":1440}}}`), "pro", now)
	if v.Five == nil || v.Five.Remaining != 0 || v.Week != nil || v.Plan != "Pro" || v.Allowed != nil {
		t.Fatal(v)
	}
	for _, b := range []string{`{}`, `bad`, `{"rateLimits":{"primary":{"windowDurationMins":300},"secondary":{"usedPercent":101,"windowDurationMins":10080},"credits":{"balance":"private"}}}`, `{"rateLimits":{"limitId":"other","primary":{"windowDurationMins":300,"usedPercent":50}}}`, `{"rateLimits":{"primary":{"windowDurationMins":300,"usedPercent":50}},"rateLimitsByLimitId":{"other":{}}}`} {
		v, _ = parseUsage(json.RawMessage(b), "private", now)
		if v.Plan != "" || v.Credits != "" || v.Five != nil || v.Week != nil {
			t.Fatal(v)
		}
	}
}

func TestQuotaThresholds(t *testing.T) {
	yes, no := true, false
	v := func(a, b int, ok *bool) Usage {
		return Usage{Five: &UsageWindow{Remaining: a}, Week: &UsageWindow{Remaining: b}, Allowed: ok}
	}
	for _, r := range []struct {
		old, next Usage
		want      string
	}{
		{Usage{}, v(3, 4, &no), ""}, {v(99, 100, &yes), v(20, 10, &no), "quota5h20,quotaWeek10"},
		{v(20, 19, &yes), v(10, 18, &yes), "quota5h10"}, {v(10, 5, &no), v(5, 3, &no), ""},
		{v(10, 5, &no), v(100, 100, nil), ""}, {v(100, 100, &no), v(100, 100, &yes), "quotaRestored"},
	} {
		if got := strings.Join(quotaChanges(r.old, r.next), ","); got != r.want {
			t.Errorf("%s != %s", got, r.want)
		}
	}
}

func TestUsageMonitor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		ws, e := up.Upgrade(w, r, nil)
		if e != nil {
			t.Error(e)
			return
		}
		defer ws.Close()
		calls, reads := 0, 0
		for {
			var q struct {
				ID     int
				Method string
				Params M
			}
			if ws.ReadJSON(&q) != nil {
				return
			}
			var res M
			switch q.Method {
			case "account/read":
				calls++
				res = M{"requiresOpenaiAuth": true, "account": M{"type": "chatgpt", "email": "hidden@private", "planType": "plus"}}
				if calls == 1 {
					ws.WriteJSON(M{"method": "account/updated", "params": M{}})
				}
				if calls == 2 {
					res = M{"requiresOpenaiAuth": false}
				}
				if q.Params["refreshToken"] != false {
					t.Error("unexpected refresh")
				}
			case "account/rateLimits/read":
				reads++
				if calls <= 2 || len(q.Params) != 1 || q.Params["excludeResetCreditDetails"] != true {
					t.Error("wrong provider or read parameters")
				}
				if reads == 3 || reads == 4 {
					ws.WriteJSON(M{"method": "account/updated", "params": M{}})
				}
				res = M{"rateLimits": M{"primary": M{"usedPercent": []int{1, 83, 99}[min(reads-1, 2)], "windowDurationMins": 300}}}
			default:
				t.Errorf("unexpected RPC %s", q.Method)
				return
			}
			if ws.WriteJSON(M{"id": q.ID, "result": res}) != nil {
				return
			}
		}
	}))
	defer srv.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{ws: ws, events: make(chan Message, 4), done: make(chan struct{})}
	go c.read()
	defer c.Close()
	var sent []string
	cleared := 0
	m := NewUsageMonitor(c, func() bool { return true }, func(kind string) { sent = append(sent, kind) }, func() { cleared++ })
	ctx := context.Background()
	if m.Read(ctx).Mode != AccountProvider {
		t.Fatal("unexpected provider")
	}
	for range 2 {
		v := m.Read(ctx)
		if v.Five == nil || v.Five.Remaining != 99 {
			t.Fatal("cache or first response", v)
		}
	}
	if v := m.read(ctx, true); v.Five == nil || v.Five.Remaining != 17 || len(sent) != 1 || sent[0] != "quota5h20" {
		t.Fatal("warning", sent, v)
	}
	m.lastRead = time.Time{}
	if v := m.Read(ctx); v.Mode != AccountUnknown || v.Five != nil {
		t.Fatal("old account response escaped", v)
	}
	if v := m.Read(ctx); v.Five == nil || v.Five.Remaining != 1 || len(sent) != 1 || cleared != 1 {
		t.Fatal("account change reused old baseline")
	}
}
