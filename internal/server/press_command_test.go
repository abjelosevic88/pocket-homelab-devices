package server

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// fakeSSH answers exec requests: "echo X" prints X, "exit N" ends with N,
// "sleep" takes 3 s. It takes user "me" with password "pw", or any key in keys.
type fakeSSH struct {
	port int
	mu   sync.Mutex
	keys []ssh.PublicKey
	ran  []string
}

func (f *fakeSSH) allow(authorized string) {
	k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(authorized))
	if err != nil {
		panic(err)
	}
	f.mu.Lock()
	f.keys = append(f.keys, k)
	f.mu.Unlock()
}

func newFakeSSH(t *testing.T) *fakeSSH {
	t.Helper()
	f := &fakeSSH{}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(priv)
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if c.User() == "me" && string(p) == "pw" {
				return nil, nil
			}
			return nil, fmt.Errorf("no")
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			for _, a := range f.keys {
				if bytes.Equal(a.Marshal(), k.Marshal()) {
					return nil, nil
				}
			}
			return nil, fmt.Errorf("no")
		},
	}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nch := range chans {
					ch, creqs, err := nch.Accept()
					if err != nil {
						continue
					}
					go func() {
						defer ch.Close()
						for req := range creqs {
							if req.Type != "exec" {
								_ = req.Reply(false, nil)
								continue
							}
							_ = req.Reply(true, nil)
							cmd := string(req.Payload[4:])
							f.mu.Lock()
							f.ran = append(f.ran, cmd)
							f.mu.Unlock()
							code := 0
							switch {
							case strings.HasPrefix(cmd, "echo "):
								fmt.Fprintln(ch, strings.TrimPrefix(cmd, "echo "))
							case strings.HasPrefix(cmd, "exit "):
								code, _ = strconv.Atoi(strings.TrimPrefix(cmd, "exit "))
								fmt.Fprintln(ch.Stderr(), "failing")
							case cmd == "sleep":
								time.Sleep(3 * time.Second)
							}
							st := make([]byte, 4)
							binary.BigEndian.PutUint32(st, uint32(code))
							_, _ = ch.SendRequest("exit-status", false, st)
							return
						}
					}()
				}
			}()
		}
	}()
	f.port = ln.Addr().(*net.TCPAddr).Port
	return f
}

func TestServersAndCommandPress(t *testing.T) {
	f := newFakeSSH(t)
	a := newApp(t, nil)
	id, _, cl := a.addButton(a.alice, "A1B2C3D4E5F6")

	// a server with a password: secrets never come back, the test signs in
	for _, bad := range []map[string]any{
		{"name": "", "host": "127.0.0.1", "username": "me", "password": "pw"},
		{"name": "S", "host": "127.0.0.1", "username": "me"},
		{"name": "S", "host": "a b", "username": "me", "password": "pw"},
		{"name": "S", "host": "127.0.0.1", "username": "me", "private_key": "not a key"},
	} {
		a.expect(400, a.alice, "POST", "/api/v1/servers", bad)
	}
	srv := a.expect(201, a.alice, "POST", "/api/v1/servers", map[string]any{"name": "Home server", "host": "127.0.0.1", "port": f.port, "username": "me", "password": "pw"})
	if srv["has_password"] != true || srv["password"] != nil || srv["pass_enc"] != nil {
		t.Fatalf("server view: %v", srv)
	}
	sid := int64(num(srv, "id"))
	if m := a.ok(a.alice, "POST", fmt.Sprintf("/api/v1/servers/%d/test", sid), nil); m["ok"] != true {
		t.Fatalf("test: %v", m)
	}
	if _, l := a.callList(a.alice, "/api/v1/servers"); len(l) != 1 || l[0].(map[string]any)["host_key"] == "" {
		t.Fatalf("host key not learned: %v", l)
	}
	// Bob reaches none of it, and cannot point his button at it
	_, bl := a.callList(a.bob, "/api/v1/servers")
	if len(bl) != 0 {
		t.Fatalf("bob sees servers: %v", bl)
	}
	a.expect(404, a.bob, "POST", fmt.Sprintf("/api/v1/servers/%d/test", sid), nil)
	a.expect(404, a.bob, "DELETE", fmt.Sprintf("/api/v1/servers/%d", sid), nil)
	bid, _, _ := a.addButton(a.bob, "B1B2C3D4E5F6")
	a.expect(400, a.bob, "PUT", fmt.Sprintf("/api/v1/devices/%d/press-action", bid), map[string]any{"short": map[string]any{"type": "command", "server_id": sid, "command": "echo hi"}})

	// a key made here: only the public half shows; with it allowed, a password-less server signs in
	k := a.expect(201, a.alice, "POST", "/api/v1/servers", map[string]any{"name": "Keyed", "host": "127.0.0.1", "port": f.port, "username": "other", "generate_key": true})
	pub, _ := k["public_key"].(string)
	if !strings.HasPrefix(pub, "ssh-ed25519 ") || k["has_key"] != true || k["has_password"] != false {
		t.Fatalf("generated key: %v", k)
	}
	if m := a.ok(a.alice, "POST", fmt.Sprintf("/api/v1/servers/%d/test", int64(num(k, "id"))), nil); m["ok"] != false {
		t.Fatalf("unauthorized key signed in: %v", m)
	}
	f.allow(pub)
	if m := a.ok(a.alice, "POST", fmt.Sprintf("/api/v1/servers/%d/test", int64(num(k, "id"))), nil); m["ok"] != true {
		t.Fatalf("authorized key: %v", m)
	}

	// short = a command that works, long = one that fails
	path := fmt.Sprintf("/api/v1/devices/%d/press-action", id)
	a.expect(400, a.alice, "PUT", path, map[string]any{"short": map[string]any{"type": "command", "server_id": sid}})
	a.expect(400, a.alice, "PUT", path, map[string]any{"short": map[string]any{"type": "command", "server_id": sid, "command": "x", "limit_s": 5000}})
	cfg := a.ok(a.alice, "PUT", path, map[string]any{"short": map[string]any{"type": "command", "server_id": sid, "command": "echo hello"},
		"long": map[string]any{"type": "command", "server_id": sid, "command": "exit 3", "limit_s": 1}})
	if s := cfg["short"].(map[string]any); s["server_name"] != "Home server" || s["limit_s"] != float64(60) || s["timeout_ms"] != float64(1500) {
		t.Fatalf("saved: %v", s)
	}
	_, ans := a.rawSync(cl.Token, buttonRequest(1, false, 3900, 0))
	if r := ans["result"].(map[string]any); r["ok"] != true || r["msg"] != "Ran on Home server" {
		t.Fatalf("short: %v", r)
	}
	_, ans = a.rawSync(cl.Token, buttonRequest(2, true, 3900, 0))
	if r := ans["result"].(map[string]any); r["ok"] != false || r["msg"] != "Exit 3 on Home server" {
		t.Fatalf("long: %v", r)
	}
	// a slow one: started (ok), stopped at its limit, and how it ended is in the log
	a.ok(a.alice, "PUT", path, map[string]any{"short": map[string]any{"type": "command", "server_id": sid, "command": "sleep", "limit_s": 1, "timeout_ms": 300}})
	_, ans = a.rawSync(cl.Token, buttonRequest(3, false, 3900, 0))
	if r := ans["result"].(map[string]any); r["ok"] != true || r["msg"] != "Started on Home server" {
		t.Fatalf("slow: %v", r)
	}
	// pressed again while it runs: fails softly, runs nothing
	_, ans = a.rawSync(cl.Token, buttonRequest(4, false, 3900, 0))
	if r := ans["result"].(map[string]any); r["ok"] != false || !strings.Contains(fmt.Sprint(r["msg"]), "still running") {
		t.Fatalf("double: %v", r)
	}
	time.Sleep(1500 * time.Millisecond)
	_, log := a.callList(a.alice, fmt.Sprintf("/api/v1/devices/%d/log", id))
	var details []string
	for _, e := range log {
		if m := e.(map[string]any); m["action"] == "press_command" {
			details = append(details, fmt.Sprint(m["detail"]))
		}
	}
	all := strings.Join(details, " | ")
	if len(details) != 3 || !strings.Contains(all, "hello") || !strings.Contains(all, "exit code 3") || !strings.Contains(all, "time limit") {
		t.Fatalf("log: %v", details)
	}

	// deleting the server: the press fails softly
	a.expect(204, a.alice, "DELETE", fmt.Sprintf("/api/v1/servers/%d", sid), nil)
	_, ans = a.rawSync(cl.Token, buttonRequest(5, false, 3900, 0))
	if r := ans["result"].(map[string]any); r["ok"] != false {
		t.Fatalf("gone: %v", r)
	}
}

func TestWakePress(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	a := newApp(t, nil)
	id, _, cl := a.addButton(a.alice, "A1B2C3D4E5F6")
	path := fmt.Sprintf("/api/v1/devices/%d/press-action", id)
	a.expect(400, a.alice, "PUT", path, map[string]any{"short": map[string]any{"type": "wake", "mac": "nope"}})
	a.expect(400, a.alice, "PUT", path, map[string]any{"short": map[string]any{"type": "wake", "mac": "a1b2c3d4e5f6", "broadcast": "my-lan"}})
	cfg := a.ok(a.alice, "PUT", path, map[string]any{"short": map[string]any{"type": "wake", "mac": "A1-B2-C3-D4-E5-F6", "broadcast": pc.LocalAddr().String(), "url": "http://dropped"}})
	if s := cfg["short"].(map[string]any); s["mac"] != "a1:b2:c3:d4:e5:f6" || s["url"] != nil {
		t.Fatalf("saved: %v", s)
	}
	_, ans := a.rawSync(cl.Token, buttonRequest(1, false, 3900, 0))
	if r := ans["result"].(map[string]any); r["ok"] != true || r["msg"] != "Wake signal sent" {
		t.Fatalf("wake: %v", r)
	}
	buf := make([]byte, 200)
	_ = pc.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, _, err := pc.ReadFrom(buf); err != nil || n != 102 || !bytes.Equal(buf[102-6:n], []byte{0xa1, 0xb2, 0xc3, 0xd4, 0xe5, 0xf6}) {
		t.Fatalf("packet: %d %v", n, err)
	}
}

func (a *app) callList(auth, path string) (int, []any) {
	a.t.Helper()
	code, _, l := a.call(auth, "GET", path, nil)
	return code, l
}
