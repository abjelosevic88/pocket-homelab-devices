package server

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/abjelosevic88/pocket-homelab-devices/internal/store"
)

// ---- a press that runs a command on a server ----
//
// The run lives on its own up to the action's limit_s; the button waits only
// timeout_ms (≤ 2 s). Done by then: ok = exit 0. Still running: "started"
// (ok). Either way, how it ended goes into the device's log. The same action
// does not run twice at once (a double press while it runs fails softly).

// pressRuns is the set of command actions running now.
type pressRuns struct {
	mu  sync.Mutex
	set map[string]bool
}

func (p *pressRuns) start(k string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.set == nil {
		p.set = map[string]bool{}
	}
	if p.set[k] {
		return false
	}
	p.set[k] = true
	return true
}

func (p *pressRuns) end(k string) {
	p.mu.Lock()
	delete(p.set, k)
	p.mu.Unlock()
}

func (s *Server) runPressCommand(ctx context.Context, d *store.Device, a pressAction) (bool, string) {
	v, err := s.store.GetServer(ctx, d.UserID, a.ServerID)
	if err != nil {
		return false, "server gone (Settings → Servers)"
	}
	key := fmt.Sprintf("%d|%d|%s", d.ID, v.ID, a.Command)
	if !s.pressRuns.start(key) {
		return false, "still running on " + v.Name
	}
	limit := time.Duration(a.LimitS) * time.Second
	if a.LimitS <= 0 || a.LimitS > 3600 {
		limit = 60 * time.Second
	}
	wait := time.Duration(a.TimeoutMS) * time.Millisecond
	if a.TimeoutMS <= 0 || a.TimeoutMS > webhookTimeoutMax {
		wait = webhookTimeoutDefault * time.Millisecond
	}
	done := make(chan sshResult, 1)
	go func() {
		defer s.pressRuns.end(key)
		rctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		res := s.runSSH(rctx, d.UserID, v, a.Command)
		done <- res
		detail := fmt.Sprintf("%s: %s → %s in %.1f s", v.Name, trimRunes(a.Command, 80), res.Message, float64(res.TookMS)/1000)
		if out := strings.TrimSpace(res.Output); out != "" {
			detail += "\n" + trimRunes(out, 1500)
		}
		_ = s.store.AddLog(context.Background(), d.UserID, d.ID, store.LogEntry{Actor: d.Name, Action: "press_command", Detail: detail})
	}()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case res := <-done:
		switch {
		case res.OK:
			return true, "Ran on " + v.Name
		case res.Exit > 0:
			return false, fmt.Sprintf("Exit %d on %s", res.Exit, v.Name)
		}
		return false, res.Message
	case <-timer.C:
		return true, "Started on " + v.Name
	case <-ctx.Done():
		return true, "Started on " + v.Name
	}
}

func trimRunes(v string, n int) string {
	v = strings.TrimSpace(v)
	if r := []rune(v); len(r) > n {
		return string(r[:n]) + "…"
	}
	return v
}
