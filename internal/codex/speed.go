package codex

import (
	"context"
	"encoding/json"
	"time"
)

// Missing data from an older server must not be presented as an explicit
// selection. Never forward arbitrary provider-specific tier names to a phone.
func speedOf(raw json.RawMessage) string {
	var tier string
	if len(raw) == 0 || json.Unmarshal(raw, &tier) != nil {
		return ""
	}
	switch tier {
	case "fast", "priority":
		return "fast"
	case "", "default", "standard":
		return "standard"
	default:
		return "other"
	}
}

func serviceTier(speed string) (string, error) {
	switch speed {
	case "fast":
		return "priority", nil
	case "standard":
		return "default", nil
	}
	return "", ErrStale
}

// The default only describes new threads. Loaded conversations can have
// different settings even when the provider and model match.
func (w *Workspace) NewThreadSpeed(ctx context.Context) string {
	if w.Only != "" || w.Root == "" || w.Lab {
		return ""
	}
	raw, err := w.Client.Call(ctx, "config/read", M{"cwd": w.Root, "includeLayers": false, "excludeOrigins": true})
	var reply struct {
		Config struct {
			ServiceTier json.RawMessage `json:"service_tier"`
		}
	}
	if err != nil || json.Unmarshal(raw, &reply) != nil || string(reply.Config.ServiceTier) == "null" {
		return ""
	}
	return speedOf(reply.Config.ServiceTier)
}

// thread/read does not normally return a service tier. Seed it once from
// start/resume and then follow thread/settings/updated on the shared socket.
// Called with s.mu held. A newer notification wins over the join response.
func (s *Session) seedSpeed(raw json.RawMessage) {
	if !s.speedObserved {
		s.speed = speedOf(raw)
	}
}

func (s *Session) setSpeed(ctx context.Context, speed string) error {
	tier, err := serviceTier(speed)
	if err != nil || s.lab {
		return ErrStale
	}
	meta, err := s.metadata(ctx)
	if err != nil {
		return err
	}
	// The thread can become active on the desktop before its event arrives.
	if meta.Status.Type != "" && meta.Status.Type != "idle" {
		return ErrStale
	}
	s.mu.Lock()
	if !s.writable || s.running || len(s.approvals)+len(s.desktop) > 0 || s.speed == "other" {
		s.mu.Unlock()
		return ErrStale
	}
	if s.speed == speed {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	// Only change subsequent turns of this one conversation. No config write,
	// turn submission, approval change or retry is involved.
	_, err = s.client.Call(ctx, "thread/settings/update", M{"threadId": s.id, "serviceTier": tier})
	if err != nil {
		return err
	}
	// The response is empty. Wait for the authoritative notification instead
	// of publishing our request as the effective setting.
	wait, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	for {
		s.mu.Lock()
		got, writable, changed := s.speed, s.writable, s.changed
		s.mu.Unlock()
		if !writable {
			return ErrStale
		}
		if got == speed {
			return nil
		}
		select {
		case <-changed:
		case <-wait.Done():
			return wait.Err()
		case <-s.client.Done():
			return ErrStale
		}
	}
}
