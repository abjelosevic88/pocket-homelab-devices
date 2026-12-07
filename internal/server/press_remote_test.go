package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A press wakes a computer or runs a saved command through Pocket Remote.
func TestButtonRemoteActions(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	cmdSlow := false
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer rem-token" {
			w.WriteHeader(401)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path+" "+fmt.Sprint(body["wait_ms"] != nil))
		slow := cmdSlow
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/machines":
			fmt.Fprint(w, `[{"id":3,"name":"PC","kind":"windows","mac_address":"aa:bb:cc:dd:ee:ff","status":{"state":"offline"}}]`)
		case "/api/v1/machines/3/wake":
			fmt.Fprint(w, `{"ok":true,"message":"Wake signal sent to PC."}`)
		case "/api/v1/machines/4/wake":
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"add the machine's network card address (Edit → Wake) to wake it from here"}`)
		case "/api/v1/commands":
			fmt.Fprint(w, `[{"id":7,"machine_id":1,"machine_name":"Home server","name":"Restart Jellyfin"}]`)
		case "/api/v1/commands/7/run":
			if w := body["wait_ms"].(float64); w < 1000 || w > 2000 {
				t.Errorf("wait_ms %v", w)
			}
			if slow {
				fmt.Fprint(w, `{"ok":true,"done":false,"message":"Restart Jellyfin started on Home server"}`)
				return
			}
			fmt.Fprint(w, `{"ok":false,"done":true,"exit":3,"message":"Restart Jellyfin ended with exit code 3"}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer remote.Close()

	a := newApp(t, nil)
	id, _, cl := a.addButton(a.alice, "A1B2C3D4E5F6")
	path := fmt.Sprintf("/api/v1/devices/%d/press-action", id)

	// not connected yet: the pickers say so, and a press fails softly
	if m := a.ok(a.alice, "GET", "/api/v1/remote/machines", nil); m["connected"] != false {
		t.Fatalf("pickers without Remote: %v", m)
	}
	for _, bad := range []map[string]any{
		{"short": map[string]any{"type": "wake"}},
		{"short": map[string]any{"type": "command"}},
		{"short": map[string]any{"type": "wake", "machine_id": 3, "timeout_ms": 5000}},
	} {
		a.expect(400, a.alice, "PUT", path, bad)
	}
	a.ok(a.alice, "PUT", path, map[string]any{"short": map[string]any{"type": "wake", "machine_id": 3, "machine_name": "PC", "url": "http://dropped"},
		"long": map[string]any{"type": "command", "command_id": 7, "command_name": "Restart Jellyfin"}})
	_, ans := a.rawSync(cl.Token, buttonRequest(1, false, 3900, 0))
	if r := ans["result"].(map[string]any); r["ok"] != false || !strings.Contains(fmt.Sprint(r["msg"]), "Remote") {
		t.Fatalf("unconnected press: %v", r)
	}

	a.ok(a.alice, "PUT", "/api/v1/settings", map[string]any{"remote_mode": "direct", "remote_url": remote.URL, "remote_token": "rem-token"})
	if m := a.ok(a.alice, "GET", "/api/v1/remote/machines", nil); m["connected"] != true || len(m["machines"].([]any)) != 1 {
		t.Fatalf("machines: %v", m)
	}
	if m := a.ok(a.alice, "GET", "/api/v1/remote/commands", nil); len(m["commands"].([]any)) != 1 {
		t.Fatalf("commands: %v", m)
	}
	cfg := a.ok(a.alice, "GET", path, nil)
	if s := cfg["short"].(map[string]any); s["url"] != nil || s["timeout_ms"] != float64(1500) {
		t.Fatalf("normalized: %v", s)
	}

	// short = wake
	start := time.Now()
	_, ans = a.rawSync(cl.Token, buttonRequest(2, false, 3900, 0))
	if r := ans["result"].(map[string]any); r["ok"] != true || r["msg"] != "Woke PC" || time.Since(start) > 2*time.Second {
		t.Fatalf("wake: %v", r)
	}
	// long = a command that fails, then one still running (= started, ok)
	_, ans = a.rawSync(cl.Token, buttonRequest(3, true, 3900, 0))
	if r := ans["result"].(map[string]any); r["ok"] != false || r["msg"] != "Exit 3: Restart Jellyfin" {
		t.Fatalf("command: %v", r)
	}
	mu.Lock()
	cmdSlow = true
	mu.Unlock()
	_, ans = a.rawSync(cl.Token, buttonRequest(4, true, 3900, 0))
	if r := ans["result"].(map[string]any); r["ok"] != true || r["msg"] != "Started Restart Jellyfin" {
		t.Fatalf("started: %v", r)
	}
	ps := a.ok(a.alice, "GET", fmt.Sprintf("/api/v1/devices/%d/presses", id), nil)["presses"].([]any)
	if p := ps[0].(map[string]any); p["action"] != "command" || p["ok"] != true {
		t.Fatalf("log: %v", p)
	}
	// a computer without a MAC address: Remote's reason, in short
	m := a.ok(a.alice, "POST", fmt.Sprintf("/api/v1/devices/%d/press-action/test", id), map[string]any{"action": map[string]any{"type": "wake", "machine_id": 4}})
	if m["ok"] != false || !strings.Contains(fmt.Sprint(m["msg"]), "network card address") {
		t.Fatalf("no mac: %v", m)
	}
}
