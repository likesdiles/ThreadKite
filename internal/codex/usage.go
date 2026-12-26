package codex

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"regexp"
	"time"
)

// Project a single default Codex bucket. Other metered models, upsell URLs,
// reset-credit identifiers and account metadata never cross the pairing boundary.
type UsageWindow struct {
	Remaining int   `json:"remaining"`
	Reset     int64 `json:"reset,omitempty"`
}

type Usage struct {
	Mode    AccountMode  `json:"mode"`
	Five    *UsageWindow `json:"five,omitempty"`
	Week    *UsageWindow `json:"week,omitempty"`
	Plan    string       `json:"plan,omitempty"`
	Credits string       `json:"credits,omitempty"`
	Allowed *bool        `json:"allowed,omitempty"`
	Checked int64        `json:"checked,omitempty"`
}

type apiWindow struct {
	Used     *int  `json:"usedPercent"`
	Duration int   `json:"windowDurationMins"`
	Reset    int64 `json:"resetsAt"`
}

type bucket struct {
	LimitID, PlanType  string
	Primary, Secondary *apiWindow
	Credits            *struct {
		Balance   string
		Unlimited bool
	}
}

func planLabel(plan string) string {
	switch plan {
	case "free":
		return "Free"
	case "go":
		return "Go"
	case "plus":
		return "Plus"
	case "pro":
		return "Pro"
	case "prolite":
		return "Pro Lite"
	case "promax":
		return "Pro Max"
	case "team":
		return "Team"
	case "business", "self_serve_business_prolite", "self_serve_business_usage_based":
		return "Business"
	case "enterprise", "enterprise_cbp_usage_based", "enterprise_cbp_automation", "ent26":
		return "Enterprise"
	case "edu", "edu_pro", "edu_plus":
		return "Edu"
	}
	return ""
}

var creditValue = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,8})?$`)

func parseUsage(raw json.RawMessage, plan string, now time.Time) (Usage, string) {
	v := Usage{Mode: AccountChatGPT, Plan: planLabel(plan)}
	var r struct {
		AccountID            string
		RateLimits           *bucket
		RateLimitsByLimitID  map[string]json.RawMessage
		OrdinaryUsageAllowed *bool
	}
	if json.Unmarshal(raw, &r) != nil {
		return v, ""
	}
	b := r.RateLimits
	if selected, ok := r.RateLimitsByLimitID["codex"]; ok {
		b = nil
		if json.Unmarshal(selected, &b) != nil {
			return v, ""
		}
	} else if len(r.RateLimitsByLimitID) > 0 && (b == nil || b.LimitID != "codex") {
		return v, ""
	}
	if b == nil || (b.LimitID != "" && b.LimitID != "codex") {
		return v, ""
	}
	v.Checked = now.Unix()
	v.Allowed = r.OrdinaryUsageAllowed
	if label := planLabel(b.PlanType); label != "" {
		v.Plan = label
	}
	if c := b.Credits; c != nil && !c.Unlimited && creditValue.MatchString(c.Balance) {
		v.Credits = c.Balance
	}
	for _, w := range []*apiWindow{b.Primary, b.Secondary} {
		if w == nil || w.Used == nil || *w.Used < 0 || *w.Used > 100 {
			continue
		}
		window := &UsageWindow{Remaining: 100 - *w.Used}
		reset := w.Reset
		if reset >= 1_000_000_000_000 {
			reset /= 1000
		}
		if reset > 0 && reset < 32_503_680_000 {
			window.Reset = reset
		}
		switch w.Duration {
		case 300:
			v.Five = window
		case 10080:
			v.Week = window
		}
	}
	return v, r.AccountID
}

// Never infer renewed access from elapsed time or a rising percentage.
func quotaChanges(old, next Usage) []string {
	var changes []string
	warning := func(before, after *UsageWindow, prefix string) {
		if before == nil || after == nil || (after.Reset > 0 && after.Reset <= next.Checked) {
			return
		}
		switch {
		case before.Remaining > 10 && after.Remaining <= 10:
			changes = append(changes, prefix+"10")
		case before.Remaining > 20 && after.Remaining <= 20:
			changes = append(changes, prefix+"20")
		}
	}
	warning(old.Five, next.Five, "quota5h")
	warning(old.Week, next.Week, "quotaWeek")
	if old.Allowed != nil && !*old.Allowed && next.Allowed != nil && *next.Allowed {
		changes = append(changes, "quotaRestored")
	}
	return changes
}

// One serialized reader per desktop. Never block its approval/event loop on
// a remote usage lookup. Sparse notifications only prompt a fresh snapshot.
type UsageMonitor struct {
	client     *Client
	subscribed func() bool
	notify     func(string)
	clear      func()
	gate       chan struct{}
	wake       chan struct{}
	last       Usage
	lastRead   time.Time
	version    uint64
	identity   [32]byte
	bucketID   [32]byte
	baseline   Usage
}

func NewUsageMonitor(c *Client, subscribed func() bool, notify func(string), clear func()) *UsageMonitor {
	return &UsageMonitor{client: c, subscribed: subscribed, notify: notify, clear: clear, gate: make(chan struct{}, 1), wake: make(chan struct{}, 1)}
}
func (m *UsageMonitor) Changed() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *UsageMonitor) Read(ctx context.Context) Usage {
	return m.read(ctx, false)
}

func (m *UsageMonitor) forget() {
	if m.baseline != (Usage{}) {
		m.clear()
	}
	m.last, m.baseline = Usage{}, Usage{}
	m.lastRead = time.Time{}
	m.bucketID = [32]byte{}
}

func (m *UsageMonitor) read(ctx context.Context, recheck bool) Usage {
	unknown := Usage{Mode: AccountUnknown}
	ctx, stop := context.WithTimeout(ctx, 9*time.Second)
	defer stop()
	select {
	case m.gate <- struct{}{}:
		defer func() { <-m.gate }()
	case <-ctx.Done():
		return unknown
	}
	// A freshly initialized App Server may send account/updated while the
	// first read is in flight. Discard that snapshot and retry once under
	// the same deadline and gate. Never reuse an earlier account's quota.
	for range 2 {
		version := m.client.accountVersion.Load()
		v := m.snapshot(ctx, version, recheck)
		if version == m.client.accountVersion.Load() {
			return v
		}
		m.forget()
		if ctx.Err() != nil {
			break
		}
	}
	return unknown
}

func (m *UsageMonitor) snapshot(ctx context.Context, version uint64, recheck bool) Usage {
	unknown := Usage{Mode: AccountUnknown}
	if m.version != version {
		m.forget()
	}
	auth, cancel := context.WithTimeout(ctx, 2*time.Second)
	raw, err := m.client.Call(auth, "account/read", M{"refreshToken": false})
	cancel()
	if err != nil || version != m.client.accountVersion.Load() {
		return unknown
	}
	mode := classifyAccount(raw)
	if mode != AccountChatGPT {
		m.forget()
		return Usage{Mode: mode}
	}
	var account struct{ Account struct{ PlanType string } }
	json.Unmarshal(raw, &account)
	// Keep only an in-memory fingerprint for cache invalidation on sign-in.
	key := sha256.Sum256(raw)
	if m.version != version || m.identity != key {
		m.forget()
		m.version, m.identity = version, key
	}
	if !recheck && time.Since(m.lastRead) < 5*time.Second {
		return m.last
	}
	result, err := m.client.Call(ctx, "account/rateLimits/read", M{"excludeResetCreditDetails": true})
	if version != m.client.accountVersion.Load() {
		return unknown
	}
	if err != nil {
		result = nil
	}
	v, id := parseUsage(result, account.Account.PlanType, time.Now())
	if ctx.Err() != nil {
		return v
	}
	m.last, m.lastRead = v, time.Now()
	if v.Checked == 0 {
		return v
	}
	bucketKey := sha256.Sum256([]byte(id))
	if m.bucketID != bucketKey {
		if m.bucketID != ([32]byte{}) {
			m.clear()
		}
		m.baseline = Usage{}
		m.bucketID = bucketKey
	}
	for _, kind := range quotaChanges(m.baseline, v) {
		m.notify(kind)
	}
	if v.Five != nil {
		m.baseline.Five = v.Five
	}
	if v.Week != nil {
		m.baseline.Week = v.Week
	}
	if v.Allowed != nil {
		m.baseline.Allowed = v.Allowed
	}
	return v
}

func (m *UsageMonitor) Watch(ctx context.Context) {
	// No account or network calls in the background until an owner opts in.
	timer := time.NewTimer(0)
	defer timer.Stop()
	var due time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.client.Done():
			return
		case <-m.wake:
			if d := time.Until(due); d > 0 {
				timer.Reset(d)
				continue
			}
		case <-timer.C:
		}
		interval := 5 * time.Minute
		if m.subscribed() {
			// A change can arrive just after a foreground read. Background
			// checks are already throttled and must bypass that cached result.
			v := m.read(ctx, true)
			for _, w := range []*UsageWindow{v.Five, v.Week} {
				if w != nil && w.Reset > 0 {
					if d := time.Until(time.Unix(w.Reset+3, 0)); d > 0 && d < interval {
						interval = d
					}
				}
			}
		}
		due = time.Now().Add(15 * time.Second)
		timer.Reset(max(interval, 15*time.Second))
	}
}
