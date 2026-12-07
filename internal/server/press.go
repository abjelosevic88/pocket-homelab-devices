package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-devices/internal/kinds"
	"github.com/abjelosevic88/pocket-homelab-devices/internal/store"
	"github.com/abjelosevic88/pocket-homelab-devices/internal/wol"
)

// ---- press devices (the Generic Button) ----
//
// A press device is off until pressed. Each press is one sync call with
// "press" {seq, long, held_ms}; the server logs it, runs the device's press
// action and answers with "result", which the LED shows before the device
// switches off. The answer must be fast (the person waits with a finger on
// the button, the battery is small) and always 200 for a known device with
// the right token: a failed action is "ok": false in the result, never an
// HTTP error (that would only blink an error code).

// pressAction is what one kind of press (short or long) does. Type picks the
// runner; the rest is the runner's settings and how the LED shows the outcome.
type pressAction struct {
	Type string `json:"type"` // none | webhook | wake | command

	// webhook
	Method    string `json:"method,omitempty"`
	URL       string `json:"url,omitempty"`
	Header    string `json:"header,omitempty"` // one "Name: value"
	Body      string `json:"body,omitempty"`
	TimeoutMS int    `json:"timeout_ms,omitempty"` // webhook, command: how long the button waits

	// wake: a Wake-on-LAN signal for this network card address, sent to the
	// broadcast address ("" = 255.255.255.255; "ip:port" for one port).
	MAC       string `json:"mac,omitempty"`
	Broadcast string `json:"broadcast,omitempty"`

	// command: a shell command run over SSH on one of the person's servers
	// (Settings → Servers), stopped after LimitS seconds. Still running when
	// the button stops waiting = started (ok); it goes on to the end and its
	// outcome goes into the device's log.
	ServerID   int64  `json:"server_id,omitempty"`
	ServerName string `json:"server_name,omitempty"`
	Command    string `json:"command,omitempty"`
	LimitS     int    `json:"limit_s,omitempty"`

	// the LED: "" = the device's default (green when ok, red when not)
	OKLED       string `json:"ok_led,omitempty"`
	OKPattern   string `json:"ok_pattern,omitempty"`
	FailLED     string `json:"fail_led,omitempty"`
	FailPattern string `json:"fail_pattern,omitempty"`
	MS          int    `json:"ms,omitempty"`  // 0 = the device's result_ms
	Msg         string `json:"msg,omitempty"` // for the device's console log when it worked; templates allowed
}

// pressConfig is a device's press action: one for short presses and, unless
// Long is nil (= the same), another for long ones.
type pressConfig struct {
	Short pressAction  `json:"short"`
	Long  *pressAction `json:"long"`
}

const (
	webhookTimeoutDefault = 1500
	webhookTimeoutMax     = 2000
	maxPressBody          = 4096
)

var (
	pressTypes   = map[string]bool{"none": true, "webhook": true, "wake": true, "command": true}
	pressLEDs    = map[string]bool{"": true, "green": true, "red": true, "orange": true, "off": true}
	pressPattern = map[string]bool{"": true, "solid": true, "blink": true}
	pressMethods = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}
)

func (a *pressAction) normalize() error {
	a.Type = strings.ToLower(strings.TrimSpace(a.Type))
	if a.Type == "" {
		a.Type = "none"
	}
	if !pressTypes[a.Type] {
		return fmt.Errorf("a press does none, webhook, wake or command, not %q", a.Type)
	}
	if !pressLEDs[a.OKLED] || !pressLEDs[a.FailLED] {
		return errors.New("the LED is green, red, orange or off")
	}
	if !pressPattern[a.OKPattern] || !pressPattern[a.FailPattern] {
		return errors.New("the LED pattern is solid or blink")
	}
	if a.MS != 0 && (a.MS < 200 || a.MS > 10000) {
		return errors.New("show the result for 200 to 10000 ms (or 0 for the button's own setting)")
	}
	if len([]rune(a.Msg)) > 64 {
		return errors.New("the message is at most 64 characters (the button keeps 32)")
	}
	if a.Type != "wake" {
		a.MAC, a.Broadcast = "", ""
	}
	if a.Type != "command" {
		a.ServerID, a.ServerName, a.Command, a.LimitS = 0, "", "", 0
	}
	if a.Type != "webhook" {
		a.Method, a.URL, a.Header, a.Body = "", "", "", ""
	}
	switch a.Type {
	case "none":
		a.TimeoutMS = 0
		return nil
	case "wake":
		a.TimeoutMS = 0
		hw, err := wol.ParseMAC(a.MAC)
		if err != nil {
			return err
		}
		a.MAC, a.Broadcast = hw.String(), strings.TrimSpace(a.Broadcast)
		return wol.CheckAddr(a.Broadcast)
	case "command":
		a.Command = strings.TrimSpace(strings.ReplaceAll(a.Command, "\r\n", "\n"))
		switch {
		case a.ServerID <= 0:
			return errors.New("pick the server to run the command on (Settings → Servers)")
		case a.Command == "":
			return errors.New("write the command to run")
		case len(a.Command) > 2000:
			return errors.New("the command is at most 2000 characters (put a longer one in a script on the server)")
		}
		if a.LimitS == 0 {
			a.LimitS = 60
		}
		if a.LimitS < 1 || a.LimitS > 3600 {
			return errors.New("let the command run 1 to 3600 seconds")
		}
		return a.checkTimeout("the command")
	}
	a.Method = strings.ToUpper(strings.TrimSpace(a.Method))
	if a.Method == "" {
		a.Method = "POST"
	}
	if !pressMethods[a.Method] {
		return errors.New("the method is GET, POST, PUT, PATCH or DELETE")
	}
	a.URL = strings.TrimSpace(a.URL)
	u, err := url.Parse(strings.NewReplacer(templateKeys()...).Replace(a.URL))
	if a.URL == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(a.URL) > 1000 {
		return errors.New("the webhook needs an http:// or https:// address")
	}
	a.Header = strings.TrimSpace(a.Header)
	if a.Header != "" {
		name, val, ok := strings.Cut(a.Header, ":")
		if !ok || strings.TrimSpace(name) == "" || strings.ContainsAny(a.Header, "\r\n") || strings.ContainsAny(strings.TrimSpace(name), " \t") || strings.TrimSpace(val) == "" {
			return errors.New("the header is one line \"Name: value\"")
		}
	}
	if len(a.Body) > maxPressBody {
		return errors.New("the body is at most 4 KiB")
	}
	return a.checkTimeout("the webhook")
}

func (a *pressAction) checkTimeout(what string) error {
	if a.TimeoutMS == 0 {
		a.TimeoutMS = webhookTimeoutDefault
	}
	if a.TimeoutMS < 200 || a.TimeoutMS > webhookTimeoutMax {
		return fmt.Errorf("wait 200 to 2000 ms for %s (the button is waiting)", what)
	}
	return nil
}

// ownServer checks that a command action's server is the person's and keeps its name.
func (s *Server) ownServer(ctx context.Context, uid int64, a *pressAction) error {
	if a == nil || a.Type != "command" {
		return nil
	}
	v, err := s.store.GetServer(ctx, uid, a.ServerID)
	if err != nil {
		return errors.New("pick one of your servers (Settings → Servers)")
	}
	a.ServerName = v.Name
	return nil
}

// templateKeys turns every placeholder into a harmless sample (to check a URL).
func templateKeys() []string {
	out := []string{}
	for _, k := range []string{"device", "device_id", "seq", "long", "held_ms", "battery", "battery_mv", "time"} {
		out = append(out, "{"+k+"}", "x")
	}
	return out
}

func parsePressConfig(raw json.RawMessage) pressConfig {
	var c pressConfig
	_ = json.Unmarshal(raw, &c)
	if c.Short.Type == "" {
		c.Short.Type = "none"
	}
	return c
}

func (c pressConfig) forPress(long bool) pressAction {
	if long && c.Long != nil {
		return *c.Long
	}
	return c.Short
}

// pressIn is what a press call tells.
type pressIn struct {
	Seq      int64
	Long     bool
	HeldMS   int64
	MV, Pct  *int64
	Charging *bool
	RSSI     *int64
	FW       string
}

func readPress(status map[string]any) (*pressIn, bool) {
	p, ok := status["press"].(map[string]any)
	if !ok {
		return nil, false
	}
	seq, ok := p["seq"].(float64)
	if !ok || seq < 0 {
		return nil, false
	}
	in := &pressIn{Seq: int64(seq)}
	in.Long, _ = p["long"].(bool)
	if h, ok := p["held_ms"].(float64); ok && h >= 0 {
		in.HeldMS = int64(h)
	}
	num := func(m map[string]any, k string, zeroUnknown bool) *int64 {
		f, ok := m[k].(float64)
		if !ok || (zeroUnknown && f == 0) {
			return nil
		}
		n := int64(f)
		return &n
	}
	if b, ok := status["battery"].(map[string]any); ok {
		in.MV, in.Pct = num(b, "mv", true), num(b, "percent", true)
		if c, ok := b["charging"].(bool); ok {
			in.Charging = &c
		}
	}
	if w, ok := status["wifi"].(map[string]any); ok {
		in.RSSI = num(w, "rssi", true)
	}
	in.FW, _ = status["fw"].(string)
	return in, true
}

// handlePress logs a press, runs the press action and returns the result
// for the answer. The same seq twice in a row (a repeated call) gets the
// stored result again without running the action a second time.
func (s *Server) handlePress(ctx context.Context, d *store.Device, k *kinds.Kind, status map[string]any, now time.Time) map[string]any {
	in, ok := readPress(status)
	if !ok {
		return map[string]any{"ok": true}
	}
	last, err := s.store.LastPress(ctx, d.ID)
	hasLast := err == nil
	if hasLast && last.Seq == in.Seq {
		var res map[string]any
		if json.Unmarshal(last.Result, &res) == nil && len(res) > 0 {
			return res
		}
		return map[string]any{"ok": last.OK}
	}
	cfg := parsePressConfig(s.store.GetPressAction(ctx, d.ID))
	act := cfg.forPress(in.Long)
	start := time.Now()
	ok, msg := s.runPressAction(ctx, d, act, in, now)
	took := time.Since(start)
	res := pressResult(act, ok, msg, in, d, now)
	b, _ := json.Marshal(res)
	p := &store.Press{DeviceID: d.ID, At: now.UTC().Format(time.RFC3339Nano), Seq: in.Seq, Long: in.Long, HeldMS: in.HeldMS,
		BatteryMV: in.MV, BatteryPct: in.Pct, Charging: in.Charging, RSSI: in.RSSI, FW: in.FW,
		Action: act.Type, OK: ok, Msg: msg, TookMS: took.Milliseconds(), Result: b}
	if hasLast {
		switch {
		case in.Seq > last.Seq+1:
			p.Lost = in.Seq - last.Seq - 1
		case in.Seq < last.Seq:
			p.Restarted = true
		}
	}
	if err := s.store.AddPress(ctx, d.UserID, p); err != nil {
		s.log.Error("press log", "device", d.HWID, "err", err)
	}
	go func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s.publish(c, d.UserID, "devices.press", fmt.Sprintf("device:%d", d.ID), map[string]any{"device_id": d.ID, "name": d.Name, "kind": d.Kind,
			"seq": in.Seq, "long": in.Long, "held_ms": in.HeldMS, "lost": p.Lost, "ok": ok, "msg": msg, "at": p.At})
	}()
	return res
}

// pressResult is the "result" of the answer: ok, and the LED when the action
// sets one (else the device's own green / red and result_ms).
func pressResult(a pressAction, ok bool, msg string, in *pressIn, d *store.Device, now time.Time) map[string]any {
	res := map[string]any{"ok": ok}
	led, pattern := a.OKLED, a.OKPattern
	if !ok {
		led, pattern = a.FailLED, a.FailPattern
	}
	if led != "" {
		res["led"] = led
	}
	if pattern != "" {
		res["pattern"] = pattern
	}
	if a.MS > 0 {
		res["ms"] = a.MS
	}
	if ok && a.Msg != "" {
		msg = fillTemplate(a.Msg, d, in, now, nil)
	}
	if r := []rune(msg); len(r) > 32 {
		msg = string(r[:32])
	}
	if msg != "" {
		res["msg"] = msg
	}
	return res
}

// runPressAction runs one action; it never takes longer than its timeout.
func (s *Server) runPressAction(ctx context.Context, d *store.Device, a pressAction, in *pressIn, now time.Time) (bool, string) {
	switch a.Type {
	case "webhook":
		return s.runWebhook(ctx, d, a, in, now)
	case "wake":
		if err := wol.Send(a.MAC, a.Broadcast); err != nil {
			return false, "wake failed: " + err.Error()
		}
		return true, "Wake signal sent"
	case "command":
		return s.runPressCommand(ctx, d, a)
	default:
		return true, ""
	}
}

var webhookClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("too many redirects")
		}
		return nil
	},
}

func (s *Server) runWebhook(ctx context.Context, d *store.Device, a pressAction, in *pressIn, now time.Time) (bool, string) {
	timeout := time.Duration(a.TimeoutMS) * time.Millisecond
	if timeout <= 0 || timeout > webhookTimeoutMax*time.Millisecond {
		timeout = webhookTimeoutDefault * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	target := fillTemplate(a.URL, d, in, now, url.QueryEscape)
	body := a.Body
	jsonBody := looksJSON(body)
	if body != "" {
		esc := func(v string) string { return v }
		if jsonBody {
			esc = jsonEscape
		}
		body = fillTemplate(body, d, in, now, esc)
	}
	var rd io.Reader
	if body != "" && a.Method != "GET" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, a.Method, target, rd)
	if err != nil {
		return false, "bad webhook address"
	}
	req.Header.Set("User-Agent", "Pocket Devices/"+Version)
	if rd != nil {
		if jsonBody {
			req.Header.Set("Content-Type", "application/json")
		} else {
			req.Header.Set("Content-Type", "text/plain; charset=utf-8")
		}
	}
	if a.Header != "" {
		name, val, _ := strings.Cut(a.Header, ":")
		req.Header.Set(strings.TrimSpace(name), fillTemplate(strings.TrimSpace(val), d, in, now, nil))
	}
	res, err := webhookClient.Do(req)
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
			return false, fmt.Sprintf("webhook timeout %d ms", timeout.Milliseconds())
		case strings.Contains(err.Error(), "connection refused"):
			return false, "webhook refused"
		case strings.Contains(err.Error(), "no such host"):
			return false, "webhook host unknown"
		}
		return false, "webhook unreachable"
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 16<<10))
	res.Body.Close()
	return res.StatusCode >= 200 && res.StatusCode < 300, "HTTP " + strconv.Itoa(res.StatusCode)
}

func looksJSON(s string) bool {
	t := strings.TrimSpace(s)
	return strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")
}

func jsonEscape(v string) string {
	b, _ := json.Marshal(v)
	return string(b[1 : len(b)-1])
}

// fillTemplate puts the press into {device} {device_id} {seq} {long}
// {held_ms} {battery} {battery_mv} {time}; esc escapes each value for where
// it goes (a URL query, a JSON string).
func fillTemplate(t string, d *store.Device, in *pressIn, now time.Time, esc func(string) string) string {
	if esc == nil {
		esc = func(v string) string { return v }
	}
	opt := func(p *int64) string {
		if p == nil {
			return ""
		}
		return strconv.FormatInt(*p, 10)
	}
	return strings.NewReplacer(
		"{device}", esc(d.Name),
		"{device_id}", esc(d.HWID),
		"{seq}", strconv.FormatInt(in.Seq, 10),
		"{long}", strconv.FormatBool(in.Long),
		"{held_ms}", strconv.FormatInt(in.HeldMS, 10),
		"{battery}", opt(in.Pct),
		"{battery_mv}", opt(in.MV),
		"{time}", esc(now.UTC().Format(time.RFC3339)),
	).Replace(t)
}

// ---- the API ----

func (s *Server) pressDevice(w http.ResponseWriter, r *http.Request) (*store.Device, *kinds.Kind, bool) {
	ctx := r.Context()
	d, err := s.store.GetDevice(ctx, actorID(ctx), idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "device")
		return nil, nil, false
	}
	k, ok := kinds.Get(d.Kind)
	if !ok || !k.Presses {
		writeErr(w, http.StatusBadRequest, "this device has no presses")
		return nil, nil, false
	}
	return d, k, true
}

// handlePresses: GET /devices/{id}/presses?before&limit → the log, newest first,
// with the last 30 days summed up.
func (s *Server) handlePresses(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.pressDevice(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	ps, err := s.store.ListPresses(ctx, d.UserID, d.ID, int64(queryInt(r, "before")), queryInt(r, "limit"))
	if err != nil {
		s.fail(w, err, "presses")
		return
	}
	since := time.Now().AddDate(0, 0, -30).UTC().Format(time.RFC3339Nano)
	writeJSON(w, http.StatusOK, map[string]any{"presses": ps, "last_30_days": s.store.PressStatsSince(ctx, d.ID, since)})
}

// handleBattery: GET /devices/{id}/battery?days=90 → the battery of every press.
func (s *Server) handleBattery(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.pressDevice(w, r)
	if !ok {
		return
	}
	days := queryInt(r, "days")
	if days <= 0 || days > 730 {
		days = 90
	}
	pts, err := s.store.BatteryTrend(r.Context(), d.UserID, d.ID, time.Now().AddDate(0, 0, -days).UTC().Format(time.RFC3339Nano))
	if err != nil {
		s.fail(w, err, "battery")
		return
	}
	writeJSON(w, http.StatusOK, pts)
}

func (s *Server) handleGetPressAction(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.pressDevice(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, parsePressConfig(s.store.GetPressAction(r.Context(), d.ID)))
}

func (s *Server) handlePutPressAction(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.pressDevice(w, r)
	if !ok {
		return
	}
	var in pressConfig
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := in.Short.normalize(); err != nil {
		writeErr(w, http.StatusBadRequest, "Short press: "+err.Error())
		return
	}
	if in.Long != nil {
		if err := in.Long.normalize(); err != nil {
			writeErr(w, http.StatusBadRequest, "Long press: "+err.Error())
			return
		}
	}
	ctx := r.Context()
	for _, a := range []*pressAction{&in.Short, in.Long} {
		if err := s.ownServer(ctx, d.UserID, a); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	b, _ := json.Marshal(in)
	if err := s.store.SetPressAction(ctx, d.UserID, d.ID, b); err != nil {
		s.fail(w, err, "press action")
		return
	}
	_ = s.store.AddLog(ctx, d.UserID, d.ID, store.LogEntry{Actor: actorName(ctx), Action: "press_action", Detail: describePress(in)})
	writeJSON(w, http.StatusOK, in)
}

func describePress(c pressConfig) string {
	one := func(a pressAction) string {
		switch a.Type {
		case "webhook":
			return a.Method + " " + a.URL
		case "wake":
			return "wake " + a.MAC
		case "command":
			return "run on " + a.ServerName + ": " + trimRunes(a.Command, 60)
		}
		return "only logged"
	}
	if c.Long == nil {
		return "every press: " + one(c.Short)
	}
	return "short: " + one(c.Short) + "; long: " + one(*c.Long)
}

// handleTestPressAction runs an action now with a made-up press (nothing is
// logged): {"long": bool, "action": {…}} tests an action before it is saved.
func (s *Server) handleTestPressAction(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.pressDevice(w, r)
	if !ok {
		return
	}
	var in struct {
		Long   bool         `json:"long"`
		Action *pressAction `json:"action"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	ctx := r.Context()
	act := parsePressConfig(s.store.GetPressAction(ctx, d.ID)).forPress(in.Long)
	if in.Action != nil {
		act = *in.Action
	}
	if err := act.normalize(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.ownServer(ctx, d.UserID, &act); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	p := &pressIn{Seq: 0, Long: in.Long}
	if last, err := s.store.LastPress(ctx, d.ID); err == nil {
		p.Seq, p.MV, p.Pct = last.Seq, last.BatteryMV, last.BatteryPct
	}
	start := time.Now()
	okRes, msg := s.runPressAction(ctx, d, act, p, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{"ok": okRes, "msg": msg, "took_ms": time.Since(start).Milliseconds(), "result": pressResult(act, okRes, msg, p, d, time.Now())})
}
