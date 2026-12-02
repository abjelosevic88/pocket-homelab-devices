package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// clockReq is a clock request: its network, revision, firmware and refusals.
func clockReq(mac, ssid string, rev int64, fw string, errs map[string]string) []byte {
	m := map[string]any{"device_id": mac, "fw": fw, "config_rev": rev,
		"config": map[string]any{"ssid": ssid, "pass": "****", "brightness": "100"},
		"wifi":   map[string]any{"ssid": ssid, "rssi": -50}}
	if errs != nil {
		m["config_errors"] = errs
	}
	b, _ := json.Marshal(m)
	return b
}

// csync is a clock call with the rate limit reset (these tests call often).
func (a *app) csync(tok string, body []byte) map[string]any {
	a.t.Helper()
	a.s.limits = newLimits()
	res, m := a.rawSync(tok, body)
	if res.StatusCode != 200 {
		a.t.Fatalf("sync %d: %v", res.StatusCode, m)
	}
	return m
}

func (a *app) wifi(path string) map[string]any {
	a.t.Helper()
	return a.ok(a.alice, "GET", path+"/wifi", nil)
}

func shown(m map[string]any) string {
	c, _ := m["change"].(map[string]any)
	if c == nil {
		return ""
	}
	return fmt.Sprint(c["shown"])
}

func (a *app) secretsLeak(t *testing.T, secret string) {
	t.Helper()
	var n int
	_ = a.st.DB.QueryRow(`SELECT COUNT(1) FROM device_log WHERE old_value LIKE ? OR new_value LIKE ? OR detail LIKE ?`, "%"+secret+"%", "%"+secret+"%", "%"+secret+"%").Scan(&n)
	if n > 0 {
		t.Fatalf("the password is in the device log")
	}
	_ = a.st.DB.QueryRow(`SELECT COUNT(1) FROM wifi_changes WHERE pass_enc LIKE ?`, "%"+secret+"%").Scan(&n)
	if n > 0 {
		t.Fatalf("the password is stored in plain text")
	}
	_, raw := exportRaw(a, a.alice)
	if strings.Contains(string(raw), secret) {
		t.Fatalf("the password is in the export")
	}
}

func TestWiFiChangeClock(t *testing.T) {
	a := newApp(t, nil)
	id, tok, _, _ := a.addClock(a.alice, "C1C2C3C4C5C6")
	path := fmt.Sprintf("/api/v1/devices/%d", id)
	const mac, secret = "C1C2C3C4C5C6", "s3cret-new-pass"

	// not offered before it called in, nor for firmware older than 0.1.8
	a.expect(409, a.alice, "POST", path+"/wifi", map[string]any{"ssid": "NewNet", "pass": secret, "confirm": true, "insecure_ok": true})
	a.csync(tok, clockReq(mac, "OldNet", 0, "0.1.7", nil))
	if w := a.wifi(path); w["can"] != false || !strings.Contains(fmt.Sprint(w["why_not"]), "0.1.8") {
		t.Fatalf("old firmware: %v", w)
	}
	a.expect(409, a.alice, "POST", path+"/wifi", map[string]any{"ssid": "NewNet", "pass": secret, "confirm": true, "insecure_ok": true})
	ans := a.csync(tok, clockReq(mac, "OldNet", 0, "0.1.8", nil))
	rev0 := int64(num(ans, "config_rev"))
	if w := a.wifi(path); w["can"] != true || w["current_ssid"] != "OldNet" || w["transport"] != "http" {
		t.Fatalf("0.1.8: %v", w)
	}

	// over plain http only when the person accepts it; the answer never shows the password
	code, m, _ := a.call(a.alice, "POST", path+"/wifi", map[string]any{"ssid": "NewNet", "pass": secret, "confirm": true})
	if code != 400 || !strings.Contains(fmt.Sprint(m["error"]), "http") {
		t.Fatalf("http without consent: %d %v", code, m)
	}
	w := a.expect(201, a.alice, "POST", path+"/wifi", map[string]any{"ssid": "NewNet", "pass": secret, "confirm": true, "insecure_ok": true})
	if b, _ := json.Marshal(w); strings.Contains(string(b), secret) || shown(w) != "waiting" {
		t.Fatalf("created: %s", b)
	}
	a.secretsLeak(t, secret)
	if a.st.StoredWiFiPasswords(t.Context()) != 1 {
		t.Fatal("the waiting password is not stored")
	}

	// the next sync carries both, once, with a newer revision
	ans = a.csync(tok, clockReq(mac, "OldNet", rev0, "0.1.8", nil))
	cfg, _ := ans["config"].(map[string]any)
	rev := int64(num(ans, "config_rev"))
	if cfg["ssid"] != "NewNet" || cfg["pass"] != secret || rev <= rev0 {
		t.Fatalf("delivery: %v", ans)
	}
	if a.st.StoredWiFiPasswords(t.Context()) != 0 {
		t.Fatal("the password is still in the database after sending")
	}
	w = a.wifi(path)
	if shown(w) != "sent" || w["change"].(map[string]any)["insecure"] != true {
		t.Fatalf("after sending: %v", w)
	}
	a.secretsLeak(t, secret)

	// the clock restarts on the new network and reports revision 0: not sent again, and done
	ans = a.csync(tok, clockReq(mac, "NewNet", 0, "0.1.8", nil))
	if c, _ := ans["config"].(map[string]any); c["ssid"] != nil || c["pass"] != nil {
		t.Fatalf("sent again after a restart: %v", ans)
	}
	if shown(a.wifi(path)) != "done" {
		t.Fatalf("not done: %v", a.wifi(path))
	}
	// nothing desired is left: a later change at the clock is not pushed back
	ans = a.csync(tok, clockReq(mac, "Phone-hotspot", 0, "0.1.8", nil))
	if c, _ := ans["config"].(map[string]any); c["ssid"] != nil {
		t.Fatalf("pushed a network back: %v", ans)
	}
	if s := settingOf(t, a.ok(a.alice, "GET", path, nil), "ssid"); s["desired"] != nil || s["reported"] != "Phone-hotspot" {
		t.Fatalf("ssid row: %v", s)
	}
}

func TestWiFiChangeOutcomes(t *testing.T) {
	a := newApp(t, nil)
	id, tok, _, _ := a.addClock(a.alice, "D1D2D3D4D5D6")
	path := fmt.Sprintf("/api/v1/devices/%d", id)
	const mac = "D1D2D3D4D5D6"
	ans := a.csync(tok, clockReq(mac, "Home", 0, "0.1.9", nil))
	rev := int64(num(ans, "config_rev"))
	send := func(ssid string) int64 {
		t.Helper()
		a.expect(201, a.alice, "POST", path+"/wifi", map[string]any{"ssid": ssid, "pass": "password-1", "confirm": true, "insecure_ok": true})
		ans := a.csync(tok, clockReq(mac, "Home", rev, "0.1.9", nil))
		if c, _ := ans["config"].(map[string]any); c["ssid"] != ssid {
			t.Fatalf("not sent: %v", ans)
		}
		return int64(num(ans, "config_rev"))
	}

	// cancelled while waiting: password gone, nothing sent
	a.expect(201, a.alice, "POST", path+"/wifi", map[string]any{"ssid": "Other", "pass": "password-1", "confirm": true, "insecure_ok": true})
	a.expect(200, a.alice, "DELETE", path+"/wifi", nil)
	if shown(a.wifi(path)) != "cancelled" || a.st.StoredWiFiPasswords(t.Context()) != 0 {
		t.Fatalf("cancel: %v", a.wifi(path))
	}
	ans = a.csync(tok, clockReq(mac, "Home", rev, "0.1.9", nil))
	if c, _ := ans["config"].(map[string]any); c["ssid"] != nil {
		t.Fatalf("a cancelled change went out: %v", ans)
	}
	rev = int64(num(ans, "config_rev"))

	// the answer was lost: still the old network → failed (send it again by hand)
	send("Lost")
	a.csync(tok, clockReq(mac, "Home", rev, "0.1.9", nil))
	if w := a.wifi(path); shown(w) != "failed" || !strings.Contains(fmt.Sprint(w["change"].(map[string]any)["reason"]), "still on Home") {
		t.Fatalf("lost answer: %v", w)
	}
	ans = a.csync(tok, clockReq(mac, "Home", rev, "0.1.9", nil))
	if c, _ := ans["config"].(map[string]any); c["ssid"] != nil {
		t.Fatalf("a failed change was resent by itself: %v", ans)
	}

	// refused by the clock
	r := send("Refused")
	a.csync(tok, clockReq(mac, "Home", r, "0.1.9", map[string]string{"pass": "too short"}))
	if w := a.wifi(path); shown(w) != "failed" || !strings.Contains(fmt.Sprint(w["change"].(map[string]any)["reason"]), "refused pass") {
		t.Fatalf("refused: %v", w)
	}

	// changed at the clock meanwhile: failed, and left as it is
	r = send("Wanted")
	ans = a.csync(tok, clockReq(mac, "Console-net", r, "0.1.9", nil))
	if w := a.wifi(path); shown(w) != "failed" || !strings.Contains(fmt.Sprint(w["change"].(map[string]any)["reason"]), "Console-net") {
		t.Fatalf("local change: %v", w)
	}
	if c, _ := ans["config"].(map[string]any); c["ssid"] != nil {
		t.Fatalf("overwrote a local change: %v", ans)
	}
	rev = r

	// nothing for 10 minutes after sending: not confirmed
	send("Silent")
	_, _ = a.st.DB.Exec(`UPDATE wifi_changes SET sent_at = ? WHERE state = 'sent'`, time.Now().Add(-11*time.Minute).UTC().Format(time.RFC3339Nano))
	_, _ = a.st.DB.Exec(`UPDATE devices SET last_seen_at = ? WHERE id = ?`, time.Now().Add(-12*time.Minute).UTC().Format(time.RFC3339Nano), id)
	if shown(a.wifi(path)) != "unconfirmed" {
		t.Fatalf("unconfirmed: %v", a.wifi(path))
	}
	// it shows up later on the new network after all: done
	a.csync(tok, clockReq(mac, "Silent", 0, "0.1.9", nil))
	if shown(a.wifi(path)) != "done" {
		t.Fatalf("late: %v", a.wifi(path))
	}

	// only the password: done with the new revision
	ans = a.csync(tok, clockReq(mac, "Silent", rev, "0.1.9", nil))
	rev = int64(num(ans, "config_rev"))
	a.expect(201, a.alice, "POST", path+"/wifi", map[string]any{"ssid": "Silent", "pass": "new-password", "confirm": true, "insecure_ok": true})
	ans = a.csync(tok, clockReq(mac, "Silent", rev, "0.1.9", nil))
	pr := int64(num(ans, "config_rev"))
	a.csync(tok, clockReq(mac, "Silent", 0, "0.1.9", nil)) // a restart says nothing yet
	if shown(a.wifi(path)) != "sent" {
		t.Fatalf("password only, after a restart: %v", a.wifi(path))
	}
	a.csync(tok, clockReq(mac, "Silent", pr, "0.1.9", nil))
	if shown(a.wifi(path)) != "done" {
		t.Fatalf("password only: %v", a.wifi(path))
	}

	// unsent for 7 days: expired, password gone
	a.expect(201, a.alice, "POST", path+"/wifi", map[string]any{"ssid": "Later", "pass": "password-1", "confirm": true, "insecure_ok": true})
	_, _ = a.st.DB.Exec(`UPDATE wifi_changes SET created_at = ? WHERE state = 'waiting'`, time.Now().Add(-8*24*time.Hour).UTC().Format(time.RFC3339Nano))
	if shown(a.wifi(path)) != "expired" || a.st.StoredWiFiPasswords(t.Context()) != 0 {
		t.Fatalf("expiry: %v", a.wifi(path))
	}
}

func TestWiFiChangeButton(t *testing.T) {
	a := newApp(t, nil)
	id, _, cl := a.addButton(a.alice, "A1B2C3D4E5F6")
	path := fmt.Sprintf("/api/v1/devices/%d", id)
	a.rawSync(cl.Token, buttonRequest(1, false, 3900, 0))
	a.expect(201, a.alice, "POST", path+"/wifi", map[string]any{"ssid": "Garage", "pass": "", "open": true, "confirm": true, "insecure_ok": true})
	// press 2 takes it
	_, ans := a.rawSync(cl.Token, buttonRequest(2, false, 3900, 0))
	cfg, _ := ans["config"].(map[string]any)
	rev := int(num(ans, "config_rev"))
	if cfg["ssid"] != "Garage" || cfg["pass"] != "" || ans["result"] == nil {
		t.Fatalf("press 2: %v", ans)
	}
	// days without a press: still "sent", never "not confirmed"
	_, _ = a.st.DB.Exec(`UPDATE wifi_changes SET sent_at = ?`, time.Now().Add(-72*time.Hour).UTC().Format(time.RFC3339Nano))
	_, _ = a.st.DB.Exec(`UPDATE devices SET last_seen_at = ? WHERE id = ?`, time.Now().Add(-72*time.Hour).UTC().Format(time.RFC3339Nano), id)
	if w := a.wifi(path); shown(w) != "sent" || w["presses"] != true {
		t.Fatalf("button waiting: %v", w)
	}
	// press 3 on the new network
	body := strings.Replace(string(buttonRequest(3, false, 3900, rev)), `"ssid":"Apolyx"`, `"ssid":"Garage"`, 1)
	_, ans = a.rawSync(cl.Token, []byte(body))
	if c, _ := ans["config"].(map[string]any); c["ssid"] != nil || shown(a.wifi(path)) != "done" {
		t.Fatalf("press 3: %v %v", ans, a.wifi(path))
	}
}

func TestWiFiValidation(t *testing.T) {
	for _, c := range []struct {
		ssid, pass string
		open, ok   bool
	}{
		{"", "password", false, false},
		{strings.Repeat("a", 32), "password", false, true},
		{strings.Repeat("a", 33), "password", false, false},
		{strings.Repeat("ž", 16), "password", false, true},  // 32 bytes
		{strings.Repeat("ž", 17), "password", false, false}, // 34 bytes
		{"Net\tTab", "password", false, false},
		{"Net", "1234567", false, false},
		{"Net", "12345678", false, true},
		{"Net", strings.Repeat("x", 63), false, true},
		{"Net", strings.Repeat("x", 64), false, false},
		{"Net", strings.Repeat("aB3", 21) + "f", false, true}, // 64 hex digits
		{"Net", "****", false, false},
		{"Net", "pässwörd-1", false, false},
		{"Net", "", true, true},
		{"Net", "password", true, false},
		{"Net", "", false, false},
	} {
		err := checkWiFi(c.ssid, c.pass, c.open)
		if (err == nil) != c.ok {
			t.Errorf("ssid %q (%d bytes) pass %q open %v: %v", c.ssid, len(c.ssid), c.pass, c.open, err)
		}
	}
}
