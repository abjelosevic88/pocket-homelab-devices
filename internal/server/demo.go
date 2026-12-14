package server

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"time"

	"github.com/abjelosevic88/pocket-homelab-devices/internal/kinds"
	"github.com/abjelosevic88/pocket-homelab-devices/internal/sim"
	"github.com/abjelosevic88/pocket-homelab-devices/internal/store"
)

// demoDev is a simulated device living inside the server (DEMO_DATA=true):
// it checks in like a real one, so every screen can be tried without hardware.
type demoDev struct {
	dev   *sim.Device
	nudge chan struct{}
	ring  bool // a clock that rings now and then until someone stops it
}

type demoSpec struct {
	kind, name, hwid, location string
	settings                   map[string]string // set here over the last weeks
	device                     map[string]string // what the device has besides its defaults
	offlineFor                 time.Duration     // > 0: stopped checking in that long ago
}

var demoHome = map[string]string{"place": "Banja Luka", "lat": "44.772186", "lon": "17.191000", "tz": "CET-1CEST,M3.5.0,M10.5.0/3"}

var demoSpecs = []demoSpec{
	{"ntp-clock", "Bedroom clock", "A1B2C3D4E5F6", "Bedroom", map[string]string{"alarm": "on", "alarm_time": "06:30", "alarm_days": "weekdays", "brightness": "40", "bright_auto": "off", "chime": "off"}, demoHome, 0},
	{"ntp-clock", "Kitchen clock", "3C71BF0A9E12", "Kitchen", map[string]string{"alarm": "off"}, map[string]string{"display": "lcd", "place": "Banja Luka", "lat": "44.772186", "lon": "17.191000", "tz": "CET-1CEST,M3.5.0,M10.5.0/3"}, 0},
	{"ntp-clock", "Office clock", "7CDFA1B3C4D5", "Office", map[string]string{"show_seconds": "off"}, map[string]string{"place": "Sarajevo", "lat": "43.856430", "lon": "18.413029"}, 52 * time.Hour},
	{"climate-sensor", "Living room climate", "84F703A1C2E0", "Living room", map[string]string{"alert_temp": "on", "temp_high": "26.0", "temp_low": "18.0"}, nil, 0},
	{"climate-sensor", "Bathroom climate", "84F703A1C2E4", "Bathroom", map[string]string{"alert_hum": "on", "hum_high": "45"}, nil, 0},
	{"air-quality", "Office air", "F412FA55B0A8", "Office", map[string]string{"co2_warn": "900", "ring_brightness": "25"}, nil, 0},
	{"contact-sensor", "Front door", "60550F1A2B3C", "Hallway", map[string]string{"open_warn_min": "5"}, nil, 0},
	{"motion-sensor", "Hallway motion", "60550F1A2B40", "Hallway", map[string]string{"hold_s": "120"}, nil, 0},
	{"smart-plug", "Coffee machine", "E8DB84C1D2E3", "Kitchen", map[string]string{"auto_off_min": "90"}, nil, 0},
	{"smart-button", "Door button", "C8C9A3B4D5E6", "Hallway", map[string]string{"result_ms": "2000"}, nil, 0},
	{"leak-sensor", "Under the sink", "48E72994B1C0", "Kitchen", map[string]string{"alert_freeze": "off"}, nil, 0},
}

// seedDemo adds one of every kind of device to the owner's account, with
// two weeks of readings and a few days of events; all but one check in live.
func (s *Server) seedDemo(ctx context.Context, owner int64) error {
	ctx = context.WithoutCancel(ctx)
	key := fmt.Sprintf("seeded:%d:demo2", owner)
	if _, _, done := s.store.CacheGet(ctx, key); done {
		return nil
	}
	if _, _, old := s.store.CacheGet(ctx, fmt.Sprintf("seeded:%d:demo", owner)); old {
		return nil // seeded by 0.1: keep what is there
	}
	rng := rand.New(rand.NewSource(42))
	now := time.Now()
	base := firstNonEmpty(s.cfg.BaseURL, "https://devices.example.com")
	for i, sp := range demoSpecs {
		k, _ := kinds.Get(sp.kind)
		live := sp.offlineFor == 0
		d := &store.Device{Kind: k.ID, Name: sp.name, HWID: sp.hwid, Location: sp.location, TokenHash: store.HashToken(store.RandomToken(20)),
			TokenHint: "demo00", NotifyOffline: true, Demo: live}
		if err := s.store.CreateDevice(ctx, owner, d, "demo"); err != nil {
			return err
		}
		dev := newDemoDev(k.ID, sp.hwid, int64(i+1), base)
		for key, v := range sp.device {
			dev.Set(key, v)
		}
		if _, _, err := s.store.SetDesired(ctx, owner, d.ID, k, sp.settings, "Aleksandar", "setting"); err != nil {
			return err
		}
		if k.Presses {
			dev.SetPressSeq(s.seedDemoPresses(ctx, owner, d, rng, now))
		}
		// the first check-in takes the revision, the second confirms it
		for range 2 {
			req := dev.Request()
			if out, err := s.syncDevice(ctx, d, mustMarshal(req), parseReq(req), dev.IP, ""); err == nil {
				dev.Apply(toResp(out))
			}
			d, _ = s.store.DeviceByID(ctx, d.ID)
		}
		// two weeks of readings
		end := now
		if !live {
			end = now.Add(-sp.offlineFor)
		}
		for t := now.Add(-14 * 24 * time.Hour); t.Before(end); t = t.Add(5 * time.Minute) {
			values := k.Values(roundTrip(dev.StatusAt(t)), d.Reported)
			values["rssi"] = math.Round(-52 - float64(i)*2 + 2*math.Sin(float64(t.Unix())/5400+float64(i)) + rng.Float64()*0.8)
			for _, r := range k.Readings {
				if f, ok := values[r.Key].(float64); ok && r.Chart {
					if err := s.store.AddReading(ctx, owner, d.ID, r.Key, t, f); err != nil {
						return err
					}
				}
			}
		}
		s.seedDemoEvents(ctx, owner, d.ID, k, rng, now)
		if !live {
			seen := end.UTC().Format(time.RFC3339Nano)
			_, _ = s.store.DB.ExecContext(ctx, `UPDATE devices SET last_seen_at = ?, online = 0, first_seen_at = ? WHERE id = ?`, seen, now.Add(-40*24*time.Hour).UTC().Format(time.RFC3339Nano), d.ID)
			_ = s.store.AddLog(ctx, owner, d.ID, store.LogEntry{Actor: "device", Action: "offline", Detail: "stopped checking in"})
			// changed while it was away: waits for its return
			_, _, _ = s.store.SetDesired(ctx, owner, d.ID, k, map[string]string{"brightness": "70"}, "Aleksandar", "setting")
			continue
		}
		if sp.name == "Kitchen clock" {
			for _, name := range []string{"sync_time", "weather_refresh"} {
				_, _ = s.store.QueueCommand(ctx, owner, d.ID, name, nil, "Aleksandar")
			}
		}
		s.demoMu.Lock()
		s.demo[d.ID] = &demoDev{dev: dev, nudge: make(chan struct{}, 1), ring: sp.name == "Bedroom clock"}
		s.demoMu.Unlock()
	}
	return s.store.CachePut(ctx, key, "1")
}

// seedDemoEvents adds three days of presses, doors and motion.
func (s *Server) seedDemoEvents(ctx context.Context, owner, deviceID int64, k *kinds.Kind, rng *rand.Rand, now time.Time) {
	if len(k.Events) == 0 {
		return
	}
	open, motion, leaked := false, false, false
	for t := now.Add(-72 * time.Hour); t.Before(now.Add(-10 * time.Minute)); t = t.Add(time.Duration(10+rng.Intn(50)) * time.Minute) {
		h := t.Hour()
		if h < 6 || h > 23 {
			continue
		}
		switch k.ID {
		case "contact-sensor":
			if rng.Float64() < 0.3 {
				_ = s.store.AddEvent(ctx, owner, deviceID, "opened", nil, t)
				_ = s.store.AddEvent(ctx, owner, deviceID, "closed", nil, t.Add(time.Duration(10+rng.Intn(120))*time.Second))
				open = !open
			}
		case "motion-sensor":
			if rng.Float64() < 0.5 {
				_ = s.store.AddEvent(ctx, owner, deviceID, "motion", nil, t)
				_ = s.store.AddEvent(ctx, owner, deviceID, "quiet", nil, t.Add(time.Duration(2+rng.Intn(10))*time.Minute))
				motion = !motion
			}
		case "leak-sensor":
			if !leaked && t.After(now.Add(-48*time.Hour)) {
				leaked = true
				_ = s.store.AddEvent(ctx, owner, deviceID, "leak", nil, t)
				_ = s.store.AddEvent(ctx, owner, deviceID, "dry", nil, t.Add(25*time.Minute))
			}
		case "smart-plug":
			if (h == 7 || h == 14) && rng.Float64() < 0.6 {
				_ = s.store.AddEvent(ctx, owner, deviceID, "switched", map[string]any{"state": "on", "by": "button"}, t)
				_ = s.store.AddEvent(ctx, owner, deviceID, "switched", map[string]any{"state": "off", "by": "auto_off"}, t.Add(90*time.Minute))
			}
		}
	}
}

func newDemoDev(kindID, hwid string, seed int64, url string) *sim.Device {
	d := sim.New(kindID, hwid, seed)
	d.Set("ssid", "Apolyx")
	d.Set("pass", "correct-horse")
	d.Set("server_url", url)
	d.Set("device_token", "demo")
	return d
}

func roundTrip(m map[string]any) map[string]any {
	var out map[string]any
	_ = json.Unmarshal(mustMarshal(m), &out)
	return out
}

func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func parseReq(r sim.Request) syncReq {
	var out syncReq
	_ = json.Unmarshal(mustMarshal(r), &out)
	return out
}

func toResp(m map[string]any) sim.Response {
	var r sim.Response
	_ = json.Unmarshal(mustMarshal(m), &r)
	return r
}

// demoLoop lets the simulated devices live: they check in every poll
// interval, a few seconds after a change, and (like a sleeping button or a
// door sensor) right away when something happens.
func (s *Server) demoLoop(ctx context.Context) {
	if ds, err := s.store.DemoDevices(ctx); err == nil {
		for i, d := range ds {
			s.demoMu.Lock()
			if _, ok := s.demo[d.ID]; !ok {
				dev := newDemoDev(d.Kind, d.HWID, int64(i+1), firstNonEmpty(s.cfg.BaseURL, "https://devices.example.com"))
				for key, v := range d.Reported {
					if v != kinds.SecretMask {
						dev.Set(key, v)
					}
				}
				dev.SetRev(d.AppliedRev)
				s.demo[d.ID] = &demoDev{dev: dev, nudge: make(chan struct{}, 1), ring: d.Name == "Bedroom clock"}
			}
			s.demoMu.Unlock()
		}
	}
	s.demoMu.Lock()
	devs := map[int64]*demoDev{}
	for id, d := range s.demo {
		devs[id] = d
	}
	s.demoMu.Unlock()
	for id, d := range devs {
		go s.runDemoDev(ctx, id, d)
	}
}

func (s *Server) runDemoDev(ctx context.Context, id int64, dd *demoDev) {
	ringAt := time.Now().Add(2 * time.Minute)
	last := time.Now()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		due := false
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			dd.dev.Tick(time.Now())
			due = dd.dev.HasPending() || (!dd.dev.Kind.Presses && time.Since(last) >= time.Duration(max(dd.dev.PollS, 10))*time.Second)
		case <-dd.nudge:
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			// a sleeping device only hears the change at its next check-in
			due = dd.dev.Kind.Power != "battery"
		}
		if !due {
			continue
		}
		s.demoMu.Lock()
		_, alive := s.demo[id]
		s.demoMu.Unlock()
		if !alive {
			return
		}
		d, err := s.store.DeviceByID(ctx, id)
		if err != nil {
			return
		}
		if dd.ring && time.Now().After(ringAt) {
			dd.dev.SetRinging(true)
			ringAt = time.Now().Add(6 * time.Hour)
		}
		req := dd.dev.Request()
		out, err := s.syncDevice(ctx, d, mustMarshal(req), parseReq(req), dd.dev.IP, "")
		last = time.Now()
		if err != nil {
			s.log.Debug("demo device", "err", err)
			continue
		}
		dd.dev.Apply(toResp(out))
	}
}

// demoNudge makes a simulated device check in soon after a change.
func (s *Server) demoNudge(id int64) {
	s.demoMu.Lock()
	dd, ok := s.demo[id]
	s.demoMu.Unlock()
	if !ok {
		return
	}
	select {
	case dd.nudge <- struct{}{}:
	default:
	}
}

// seedDemoPresses adds two weeks of presses of a press device (a few lost,
// the battery going down) and returns the last press number.
func (s *Server) seedDemoPresses(ctx context.Context, owner int64, d *store.Device, rng *rand.Rand, now time.Time) int64 {
	_ = s.store.SetPressAction(ctx, owner, d.ID, json.RawMessage(`{"short":{"type":"none","msg":"logged"},"long":{"type":"none","ok_led":"orange","msg":"long press"}}`))
	seq := int64(0)
	mv := 4080.0
	for t := now.Add(-14 * 24 * time.Hour); t.Before(now.Add(-30 * time.Minute)); t = t.Add(time.Duration(40+rng.Intn(400)) * time.Minute) {
		if h := t.Hour(); h < 7 || h > 22 {
			continue
		}
		seq++
		lost := int64(0)
		if rng.Float64() < 0.04 {
			lost = 1 + int64(rng.Intn(2))
			seq += lost
		}
		mv -= 2 + rng.Float64()*3
		long := rng.Float64() < 0.2
		m, p, rssi := int64(math.Round(mv)), int64(math.Max(1, math.Round((mv-3300)/8.5))), int64(-55-rng.Intn(10))
		charging := false
		res := map[string]any{"ok": true, "msg": "logged"}
		if long {
			res = map[string]any{"ok": true, "led": "orange", "msg": "long press"}
		}
		b, _ := json.Marshal(res)
		_ = s.store.AddPress(ctx, owner, &store.Press{DeviceID: d.ID, At: t.UTC().Format(time.RFC3339Nano), Seq: seq, Long: long, HeldMS: map[bool]int64{true: 1000, false: int64(120 + rng.Intn(200))}[long],
			Lost: lost, BatteryMV: &m, BatteryPct: &p, Charging: &charging, RSSI: &rssi, FW: "0.1.0", Action: "none", OK: true, Msg: res["msg"].(string), TookMS: 0, Result: b})
	}
	return seq
}

// seedDemoPlans adds two starter visual plans (a Home floor plan linked to the
// simulated devices, and a Backyard & garden plan with planned outdoor gear).
func (s *Server) seedDemoPlans(ctx context.Context, owner int64) error {
	ctx = context.WithoutCancel(ctx)
	key := fmt.Sprintf("seeded:%d:demo-plans", owner)
	if _, _, done := s.store.CacheGet(ctx, key); done {
		return nil
	}
	ds, err := s.store.ListDevices(ctx, owner)
	if err != nil {
		return err
	}
	byName := map[string]int64{}
	for _, d := range ds {
		byName[d.Name] = d.ID
	}
	devID := func(name string) any {
		if id, ok := byName[name]; ok && id > 0 {
			return id
		}
		return nil
	}
	rect := func(x, y, w, h int) []map[string]int {
		return []map[string]int{{"x": x, "y": y}, {"x": x + w, "y": y}, {"x": x + w, "y": y + h}, {"x": x, "y": y + h}}
	}
	homeData := map[string]any{
		"zones": []map[string]any{
			{"id": "z-living", "name": "Living room", "preset": "room", "points": rect(0, 0, 500, 420)},
			{"id": "z-bedroom", "name": "Bedroom", "preset": "room", "points": rect(500, 0, 380, 340)},
			{"id": "z-office", "name": "Office", "preset": "room", "points": rect(880, 0, 300, 340)},
			{"id": "z-kitchen", "name": "Kitchen", "preset": "wet", "points": rect(0, 420, 340, 300)},
			{"id": "z-bath", "name": "Bathroom", "preset": "wet", "points": rect(340, 420, 220, 300)},
			{"id": "z-hall", "name": "Hallway", "preset": "hall", "points": rect(560, 340, 620, 200)},
		},
		"barriers": []map[string]any{
			{"id": "b-entry", "kind": "gate", "a": map[string]int{"x": 780, "y": 540}, "b": map[string]int{"x": 870, "y": 540}},
		},
		"nodes": []map[string]any{
			{"id": "n-living-clim", "device_id": devID("Living room climate"), "blueprint": "climate-sensor", "label": "Living room climate", "x": 140, "y": 110, "coverage": map[string]any{"shape": "circle", "radius": 320}},
			{"id": "n-bed-clock", "device_id": devID("Bedroom clock"), "blueprint": "ntp-clock", "label": "Bedroom clock", "x": 690, "y": 65},
			{"id": "n-office-air", "device_id": devID("Office air"), "blueprint": "air-quality", "label": "Office air", "x": 1030, "y": 240, "coverage": map[string]any{"shape": "circle", "radius": 260}},
			{"id": "n-office-clock", "device_id": devID("Office clock"), "blueprint": "ntp-clock", "label": "Office clock", "x": 1080, "y": 65},
			{"id": "n-kitchen-clock", "device_id": devID("Kitchen clock"), "blueprint": "ntp-clock", "label": "Kitchen clock", "x": 95, "y": 485},
			{"id": "n-coffee", "device_id": devID("Coffee machine"), "blueprint": "smart-plug", "label": "Coffee machine", "x": 265, "y": 495},
			{"id": "n-sink", "device_id": devID("Under the sink"), "blueprint": "leak-sensor", "label": "Under the sink", "x": 95, "y": 655, "coverage": map[string]any{"shape": "circle", "radius": 110}},
			{"id": "n-bath-clim", "device_id": devID("Bathroom climate"), "blueprint": "climate-sensor", "label": "Bathroom climate", "x": 450, "y": 635},
			{"id": "n-door-btn", "device_id": devID("Door button"), "blueprint": "smart-button", "label": "Door button", "x": 700, "y": 490},
			{"id": "n-front-door", "device_id": devID("Front door"), "blueprint": "contact-sensor", "label": "Front door", "x": 830, "y": 540},
			{"id": "n-hall-motion", "device_id": devID("Hallway motion"), "blueprint": "motion-sensor", "label": "Hallway motion", "x": 1080, "y": 395, "coverage": map[string]any{"shape": "cone", "radius": 420, "angle": 100, "heading": 150}},
			{"id": "n-router", "device_id": nil, "blueprint": "wifi-ap", "label": "Main WiFi router", "x": 620, "y": 385, "planned": false, "coverage": map[string]any{"shape": "circle", "radius": 680}},
			{"id": "n-entry-cam", "device_id": nil, "blueprint": "camera", "label": "Porch camera", "x": 955, "y": 565, "planned": true, "notes": "PoE camera covering front path", "coverage": map[string]any{"shape": "cone", "radius": 380, "angle": 110, "heading": 105}},
		},
		"links": []map[string]any{
			{"id": "l-btn-coffee", "from": "n-door-btn", "to": "n-coffee", "kind": "trigger", "label": "Short press → coffee on"},
			{"id": "l-motion-cam", "from": "n-hall-motion", "to": "n-entry-cam", "kind": "trigger", "label": "Motion → record clip"},
			{"id": "l-router-cam", "from": "n-router", "to": "n-entry-cam", "kind": "power", "label": "PoE cable"},
		},
		"labels": []map[string]any{
			{"id": "lb-entry", "text": "Front entrance", "x": 825, "y": 600},
		},
	}
	gardenData := map[string]any{
		"zones": []map[string]any{
			{"id": "g-house", "name": "House", "preset": "room", "points": rect(0, 0, 750, 320)},
			{"id": "g-patio", "name": "Patio", "preset": "patio", "points": rect(80, 320, 480, 220)},
			{"id": "g-lawn", "name": "Back lawn", "preset": "lawn", "points": rect(0, 540, 920, 540)},
			{"id": "g-beds", "name": "Vegetable beds", "preset": "garden", "points": rect(920, 420, 340, 420)},
			{"id": "g-shed", "name": "Garden shed", "preset": "shed", "points": rect(960, 860, 280, 220)},
			{"id": "g-drive", "name": "Driveway", "preset": "driveway", "points": rect(750, 0, 510, 420)},
		},
		"barriers": []map[string]any{
			{"id": "gb-f1", "kind": "fence", "a": map[string]int{"x": 0, "y": 1080}, "b": map[string]int{"x": 1260, "y": 1080}},
			{"id": "gb-f2", "kind": "hedge", "a": map[string]int{"x": 0, "y": 320}, "b": map[string]int{"x": 0, "y": 1080}},
			{"id": "gb-f3", "kind": "fence", "a": map[string]int{"x": 1260, "y": 0}, "b": map[string]int{"x": 1260, "y": 1080}},
			{"id": "gb-gate", "kind": "gate", "a": map[string]int{"x": 920, "y": 0}, "b": map[string]int{"x": 1160, "y": 0}},
		},
		"nodes": []map[string]any{
			{"id": "gn-cam-drive", "device_id": nil, "blueprint": "camera", "label": "Driveway camera", "x": 750, "y": 290, "planned": true, "coverage": map[string]any{"shape": "cone", "radius": 620, "angle": 105, "heading": 330}},
			{"id": "gn-cam-back", "device_id": nil, "blueprint": "camera", "label": "Patio camera", "x": 140, "y": 330, "planned": true, "coverage": map[string]any{"shape": "cone", "radius": 720, "angle": 115, "heading": 55}},
			{"id": "gn-ap", "device_id": nil, "blueprint": "wifi-ap", "label": "Outdoor WiFi AP", "x": 540, "y": 330, "planned": true, "coverage": map[string]any{"shape": "circle", "radius": 900}},
			{"id": "gn-soil", "device_id": nil, "blueprint": "soil-sensor", "label": "Veg bed soil", "x": 1080, "y": 620, "planned": true, "coverage": map[string]any{"shape": "circle", "radius": 180}},
			{"id": "gn-sprinkler", "device_id": nil, "blueprint": "sprinkler", "label": "Bed irrigation valve", "x": 940, "y": 620, "planned": true, "coverage": map[string]any{"shape": "cone", "radius": 320, "angle": 140, "heading": 0}},
			{"id": "gn-shed-hub", "device_id": nil, "blueprint": "relay", "label": "Shed relay box", "x": 1060, "y": 950, "planned": true},
			{"id": "gn-gate-ctrl", "device_id": nil, "blueprint": "gate-ctrl", "label": "Driveway gate", "x": 920, "y": 30, "planned": true},
		},
		"links": []map[string]any{
			{"id": "gl-soil-valve", "from": "gn-soil", "to": "gn-sprinkler", "kind": "trigger", "label": "Dry soil → water 10 min"},
			{"id": "gl-shed-valve", "from": "gn-shed-hub", "to": "gn-sprinkler", "kind": "power", "label": "24V valve line"},
			{"id": "gl-ap-shed", "from": "gn-ap", "to": "gn-shed-hub", "kind": "network", "label": "WiFi"},
			{"id": "gl-ap-gate", "from": "gn-ap", "to": "gn-gate-ctrl", "kind": "network", "label": "WiFi"},
		},
		"labels": []map[string]any{
			{"id": "glb-tap", "text": "Water tap", "x": 900, "y": 710},
		},
	}
	for _, spec := range []struct {
		name, kind, notes string
		data              any
	}{
		{"Home network", "home", "Indoor floor plan with connected sensors, clocks, and planned porch camera.", homeData},
		{"Backyard & garden", "garden", "Outdoor coverage plan for cameras, WiFi reach, and bed irrigation.", gardenData},
	} {
		b, _ := json.Marshal(spec.data)
		p := &store.Plan{Name: spec.name, Kind: spec.kind, Notes: spec.notes, Unit: "m", Data: b}
		if err := s.store.CreatePlan(ctx, owner, p); err != nil {
			return err
		}
	}
	return s.store.CachePut(ctx, key, "1")
}
