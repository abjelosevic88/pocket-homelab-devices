package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abjelosevic88/pocket-homelab-devices/internal/sim"
)

func (a *app) addButton(auth, mac string) (int64, *sim.Device, *sim.Client) {
	a.t.Helper()
	m := a.expect(201, auth, "POST", "/api/v1/devices", map[string]any{"kind": "smart-button", "name": "Door button", "hw_id": mac})
	setup, _ := m["setup"].([]any)
	tok, _ := m["token"].(string)
	if len(setup) != 5 || setup[2] != "cfg set server_url https://devices.test" || setup[3] != "cfg set device_token "+tok || setup[4] != "cfg set remote on" {
		a.t.Fatalf("setup lines: %v", setup)
	}
	dev := sim.New("smart-button", mac, 3)
	return int64(num(m["device"].(map[string]any), "id")), dev, &sim.Client{URL: a.url, Token: tok}
}

// The example request of server-protocol.md, as the button sends it.
func buttonRequest(seq int, long bool, mv int, rev int) []byte {
	b, _ := json.Marshal(map[string]any{
		"device_id": "A1B2C3D4E5F6", "device_type": "smart-button", "fw": "0.1.0", "reset_reason": "power-on", "uptime_s": 4, "heap_free": 181076,
		"press":      map[string]any{"seq": seq, "long": long, "held_ms": map[bool]int{true: 1000, false: 180}[long]},
		"battery":    map[string]any{"mv": mv, "percent": max(0, (mv-3300)*100/850), "charging": false},
		"wifi":       map[string]any{"ssid": "Apolyx", "rssi": -52, "channel": 10, "ip": "192.168.100.68"},
		"ota":        map[string]any{"slot": "ota_0", "state": "idle", "pending": false, "key": true},
		"config_rev": rev, "config": map[string]any{"ssid": "Apolyx", "pass": "****", "result_ms": "1500", "long_press_ms": "1000", "bat_low_mv": "3500"},
	})
	return b
}

func TestButtonPresses(t *testing.T) {
	a := newApp(t, nil)
	id, _, cl := a.addButton(a.alice, "A1B2C3D4E5F6")
	path := fmt.Sprintf("/api/v1/devices/%d", id)

	// a press: 200, a result, the time, no poll interval
	start := time.Now()
	res, ans := a.rawSync(cl.Token, buttonRequest(42, false, 3912, 0))
	if res.StatusCode != 200 || time.Since(start) > time.Second {
		t.Fatalf("answer %d after %v", res.StatusCode, time.Since(start))
	}
	r, _ := ans["result"].(map[string]any)
	if r["ok"] != true || ans["poll_s"] != nil || ans["time"].(map[string]any)["unix_ms"] == nil {
		t.Fatalf("answer: %v", ans)
	}
	// the same seq again: no second log row, same result
	_, again := a.rawSync(cl.Token, buttonRequest(42, false, 3912, 0))
	if fmt.Sprint(again["result"]) != fmt.Sprint(ans["result"]) {
		t.Fatalf("repeat: %v", again)
	}
	// three presses lost, then a long one with a low battery
	a.rawSync(cl.Token, buttonRequest(46, true, 3450, 0))
	pl := a.ok(a.alice, "GET", path+"/presses", nil)
	ps := pl["presses"].([]any)
	if len(ps) != 2 {
		t.Fatalf("log: %v", ps)
	}
	p0 := ps[0].(map[string]any)
	if num(p0, "seq") != 46 || num(p0, "lost") != 3 || p0["long"] != true || num(p0, "battery_mv") != 3450 || num(p0, "rssi") != -52 || p0["fw"] != "0.1.0" {
		t.Fatalf("press: %v", p0)
	}
	if st := pl["last_30_days"].(map[string]any); num(st, "presses") != 2 || num(st, "lost") != 3 || num(st, "long") != 1 {
		t.Fatalf("stats: %v", st)
	}
	d := a.ok(a.alice, "GET", path, nil)["device"].(map[string]any)
	if d["state"] != "asleep" {
		t.Fatalf("state %v", d["state"])
	}
	alerts := fmt.Sprint(d["alerts"])
	if !strings.Contains(alerts, "battery_low_mv") {
		t.Fatalf("bat_low_mv rule: %v", alerts)
	}
	if bt := a.expectList(a.alice, path+"/battery"); len(bt) != 2 {
		t.Fatalf("battery trend: %v", bt)
	}
	// the counter erased (cfg_reset): back to 1 is no loss
	a.rawSync(cl.Token, buttonRequest(1, false, 4000, 0))
	p0 = a.ok(a.alice, "GET", path+"/presses", nil)["presses"].([]any)[0].(map[string]any)
	if p0["restarted"] != true || num(p0, "lost") != 0 {
		t.Fatalf("restart: %v", p0)
	}
	// battery mv 0 = unknown: no reading, no alert
	a.rawSync(cl.Token, buttonRequest(2, false, 0, 0))
	p0 = a.ok(a.alice, "GET", path+"/presses", nil)["presses"].([]any)[0].(map[string]any)
	if p0["battery_mv"] != nil {
		t.Fatalf("mv 0 stored: %v", p0)
	}
}

func TestButtonWebhook(t *testing.T) {
	var mu sync.Mutex
	var got []string
	status := 200
	slow := time.Duration(0)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.String()+" "+r.Header.Get("X-Key")+" "+r.Header.Get("Content-Type")+" "+string(b))
		st, sl := status, slow
		mu.Unlock()
		time.Sleep(sl)
		w.WriteHeader(st)
	}))
	defer hook.Close()
	a := newApp(t, nil)
	id, _, cl := a.addButton(a.alice, "A1B2C3D4E5F6")
	path := fmt.Sprintf("/api/v1/devices/%d/press-action", id)

	for _, bad := range []map[string]any{
		{"short": map[string]any{"type": "webhook", "url": "ftp://x"}},
		{"short": map[string]any{"type": "webhook", "url": hook.URL, "timeout_ms": 5000}},
		{"short": map[string]any{"type": "webhook", "url": hook.URL, "header": "no colon"}},
		{"short": map[string]any{"type": "lamp"}},
		{"short": map[string]any{"type": "none", "ok_led": "blue"}},
	} {
		a.expect(400, a.alice, "PUT", path, bad)
	}
	// short presses only logged; long ones call the webhook
	a.ok(a.alice, "PUT", path, map[string]any{
		"short": map[string]any{"type": "none"},
		"long": map[string]any{"type": "webhook", "method": "POST", "url": hook.URL + "/hook?d={device}&s={seq}", "header": "X-Key: k-{device_id}",
			"body": `{"device":"{device}","seq":{seq},"long":{long},"battery":{battery}}`, "ok_led": "orange", "ok_pattern": "blink", "ms": 3000, "msg": "door {seq}"},
	})
	_, ans := a.rawSync(cl.Token, buttonRequest(1, false, 3912, 0))
	if r := ans["result"].(map[string]any); r["ok"] != true || len(got) != 0 {
		t.Fatalf("short: %v %v", r, got)
	}
	_, ans = a.rawSync(cl.Token, buttonRequest(2, true, 3912, 0))
	r := ans["result"].(map[string]any)
	if r["ok"] != true || r["led"] != "orange" || r["pattern"] != "blink" || num(r, "ms") != 3000 || r["msg"] != "door 2" {
		t.Fatalf("long: %v", r)
	}
	if len(got) != 1 || got[0] != `POST /hook?d=Door+button&s=2 k-A1B2C3D4E5F6 application/json {"device":"Door button","seq":2,"long":true,"battery":72}` {
		t.Fatalf("webhook got %q", got)
	}
	// the target fails: still 200, ok false, red by default, the reason in msg
	mu.Lock()
	status = 500
	mu.Unlock()
	res, ans := a.rawSync(cl.Token, buttonRequest(3, true, 3912, 0))
	r = ans["result"].(map[string]any)
	if res.StatusCode != 200 || r["ok"] != false || r["led"] != nil || r["msg"] != "HTTP 500" {
		t.Fatalf("failed webhook: %d %v", res.StatusCode, r)
	}
	// too slow: cut off at the timeout, the answer stays fast
	a.ok(a.alice, "PUT", path, map[string]any{"short": map[string]any{"type": "webhook", "url": hook.URL, "timeout_ms": 300, "fail_led": "red", "fail_pattern": "blink"}})
	mu.Lock()
	slow, status = 2*time.Second, 200
	mu.Unlock()
	start := time.Now()
	res, ans = a.rawSync(cl.Token, buttonRequest(4, false, 3912, 0))
	r = ans["result"].(map[string]any)
	if took := time.Since(start); res.StatusCode != 200 || took > time.Second || r["ok"] != false || r["pattern"] != "blink" || !strings.Contains(fmt.Sprint(r["msg"]), "timeout") {
		t.Fatalf("slow webhook: %d after %v: %v", res.StatusCode, took, r)
	}
	ps := a.ok(a.alice, "GET", fmt.Sprintf("/api/v1/devices/%d/presses", id), nil)["presses"].([]any)
	if p := ps[0].(map[string]any); p["ok"] != false || p["action"] != "webhook" || num(p, "took_ms") > 900 {
		t.Fatalf("logged: %v", p)
	}
	// test button: runs the action, logs no press
	mu.Lock()
	slow = 0
	mu.Unlock()
	out := a.ok(a.alice, "POST", path+"/test", map[string]any{"long": false})
	if out["ok"] != true || out["msg"] != "HTTP 200" || len(a.ok(a.alice, "GET", fmt.Sprintf("/api/v1/devices/%d/presses", id), nil)["presses"].([]any)) != 4 {
		t.Fatalf("test: %v", out)
	}
}

// Settings and commands go out with the next press, in order; the button
// cannot acknowledge them.
func TestButtonSettingsAndCommands(t *testing.T) {
	a := newApp(t, nil)
	id, dev, cl := a.addButton(a.alice, "A1B2C3D4E5F7")
	path := fmt.Sprintf("/api/v1/devices/%d", id)
	a.sync(cl, dev) // first press
	a.ok(a.alice, "PUT", path+"/settings", map[string]any{"values": map[string]any{"result_ms": 2500, "long_press_ms": "800"}})
	a.expect(400, a.alice, "PUT", path+"/settings", map[string]any{"values": map[string]any{"result_ms": 100}})
	a.expect(400, a.alice, "PUT", path+"/settings", map[string]any{"values": map[string]any{"server_url": "https://x.example"}})
	a.expect(400, a.alice, "POST", path+"/commands", map[string]any{"name": "cfg_reset", "confirm": true}) // twice
	a.expect(201, a.alice, "POST", path+"/commands", map[string]any{"name": "reboot", "confirm": true})
	if s := settingOf(t, a.ok(a.alice, "GET", path, nil), "result_ms"); s["pending"] != true {
		t.Fatalf("pending: %v", s)
	}
	a.sync(cl, dev) // the press that takes it
	if dev.Get("result_ms") != "2500" || dev.Get("long_press_ms") != "800" {
		t.Fatalf("button has %s / %s", dev.Get("result_ms"), dev.Get("long_press_ms"))
	}
	cs := a.expectList(a.alice, path+"/commands")
	if c := cs[0].(map[string]any); c["name"] != "reboot" || c["state"] != "sent" {
		t.Fatalf("command: %v", c)
	}
	a.sync(cl, dev) // the press after reports it
	if s := settingOf(t, a.ok(a.alice, "GET", path, nil), "result_ms"); s["pending"] != false || s["reported"] != "2500" {
		t.Fatalf("applied: %v", s)
	}
	// secrets come as **** and are never written back
	if s := settingOf(t, a.ok(a.alice, "GET", path, nil), "pass"); s["desired"] != nil {
		t.Fatalf("pass: %v", s)
	}
}

// A button added as a clock (or the other way round) gets 404 and the page says why.
func TestWrongDeviceType(t *testing.T) {
	a := newApp(t, nil)
	_, tok, _, _ := a.addClock(a.alice, "A1B2C3D4E5F8")
	b := buttonRequest(1, false, 3900, 0)
	b = []byte(strings.Replace(string(b), "A1B2C3D4E5F6", "A1B2C3D4E5F8", 1))
	res, m := a.rawSync(tok, b)
	if res.StatusCode != 404 || !strings.Contains(fmt.Sprint(m["error"]), "Smart button") {
		t.Fatalf("wrong type: %d %v", res.StatusCode, m)
	}
	// a Smart button may say smart-button or, with its first firmware, generic-button
	id, _, bcl := a.addButton(a.alice, "A1B2C3D4E5FA")
	for _, typ := range []string{"smart-button", "generic-button"} {
		body := strings.Replace(strings.Replace(string(buttonRequest(5, false, 3900, 0)), "A1B2C3D4E5F6", "A1B2C3D4E5FA", 1), `"device_type":"smart-button"`, `"device_type":"`+typ+`"`, 1)
		if res, m := a.rawSync(bcl.Token, []byte(body)); res.StatusCode != 200 || m["result"] == nil {
			t.Fatalf("%s: %d %v", typ, res.StatusCode, m)
		}
	}
	if d := a.ok(a.alice, "GET", fmt.Sprintf("/api/v1/devices/%d", id), nil)["device"].(map[string]any); d["kind"] != "smart-button" {
		t.Fatalf("kind %v", d["kind"])
	}
	// a clock without device_type stays fine
	body, _ := json.Marshal(map[string]any{"device_id": "A1B2C3D4E5F8", "fw": "0.1.0", "config_rev": 0})
	if res, _ := a.rawSync(tok, body); res.StatusCode != 200 {
		t.Fatalf("clock without device_type: %d", res.StatusCode)
	}
}

// The button's firmware is its own kind: a clock release is not offered to it.
func TestButtonFirmware(t *testing.T) {
	a := newApp(t, nil)
	_, clock := a.upload(a.alice, map[string][]byte{"apx-ntp-clock-0.1.2.bin": fakeApp("0.1.2", 4096), "apx-ntp-clock-0.1.2.bin.sig": fakeSig()})
	id, dev, cl := a.addButton(a.alice, "A1B2C3D4E5F9")
	a.sync(cl, dev)
	a.expect(400, a.alice, "POST", fmt.Sprintf("/api/v1/devices/%d/firmware", id), map[string]any{"confirm": true, "firmware_id": num(clock, "id")})
	out := a.ok(a.alice, "POST", fmt.Sprintf("/api/v1/firmware/%d/update", int(num(clock, "id"))), map[string]any{"confirm": true, "device_ids": []int64{id}})
	if len(out["queued"].([]any)) != 0 {
		t.Fatalf("clock firmware queued for a button: %v", out)
	}
}
