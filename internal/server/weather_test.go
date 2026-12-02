package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/abjelosevic88/pocket-homelab-devices/internal/config"
)

// fakeOpenMeteo answers the forecast (temperature_2m) and geocoding APIs.
type fakeOpenMeteo struct {
	temp  atomic.Value // string: the JSON number to answer, "" = HTTP 500
	calls atomic.Int64
	url   string
}

func newFakeOpenMeteo(t *testing.T) *fakeOpenMeteo {
	f := &fakeOpenMeteo{}
	f.temp.Store("8.43")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/forecast":
			f.calls.Add(1)
			if r.URL.Query().Get("current") != "temperature_2m" || r.URL.Query().Get("latitude") == "" {
				http.Error(w, `{"reason":"bad query"}`, 400)
				return
			}
			v := f.temp.Load().(string)
			if v == "" {
				http.Error(w, `{"error":true,"reason":"down for a moment"}`, 500)
				return
			}
			fmt.Fprintf(w, `{"latitude":%s,"current":{"time":"2026-12-02T11:00","temperature_2m":%s}}`, r.URL.Query().Get("latitude"), v)
		case "/v1/search":
			if strings.EqualFold(r.URL.Query().Get("name"), "Banja Luka") {
				fmt.Fprint(w, `{"results":[{"name":"Banja Luka","admin1":"Republika Srpska","country":"Bosnia and Herzegovina","country_code":"BA","latitude":44.77583,"longitude":17.18556,"timezone":"Europe/Sarajevo"}]}`)
				return
			}
			fmt.Fprint(w, `{"generationtime_ms":0.1}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	f.url = ts.URL
	return f
}

func syncBody(hw string, rev int) []byte {
	return []byte(fmt.Sprintf(`{"device_id":%q,"fw":"test","config_rev":%d}`, hw, rev))
}

func TestServerWeather(t *testing.T) {
	om := newFakeOpenMeteo(t)
	a := newApp(t, func(c *config.Config) { c.OpenMeteoURL, c.OpenMeteoGeocodingURL = om.url, om.url })
	id, tok, _, _ := a.addClock(a.alice, "9C139E4E3C60")
	path := fmt.Sprintf("/api/v1/devices/%d", id)

	// no coordinates: a valid answer without "weather", time in ms too
	res, m := a.rawSync(tok, syncBody("9C139E4E3C60", 0))
	if res.StatusCode != 200 {
		t.Fatalf("sync %d %v", res.StatusCode, m)
	}
	if _, has := m["weather"]; has {
		t.Fatalf("weather without a place: %v", m)
	}
	tm := m["time"].(map[string]any)
	if num(tm, "unix") < 1.7e9 || num(tm, "unix_ms") < 1.7e12 {
		t.Fatalf("time: %v", tm)
	}
	if om.calls.Load() != 0 {
		t.Fatal("fetched without coordinates")
	}
	d := a.ok(a.alice, "GET", path, nil)
	if w := d["weather"].(map[string]any); w["state"] != "no_place" {
		t.Fatalf("status without a place: %v", w)
	}

	// a town typed by hand: coordinates looked up, saved in one revision
	d = a.ok(a.alice, "PUT", path+"/settings", map[string]any{"values": map[string]any{"place": "Banja Luka"}})
	if n, _ := d["notice"].(map[string]any); n["level"] != "ok" || !strings.Contains(n["text"].(string), "44.7758") {
		t.Fatalf("notice: %v", d["notice"])
	}
	desired := map[string]string{}
	for _, r := range d["settings"].([]any) {
		row := r.(map[string]any)
		if v, ok := row["desired"].(string); ok {
			desired[row["key"].(string)] = v
		}
	}
	if desired["place"] != "Banja Luka" || desired["lat"] != "44.775830" || desired["lon"] != "17.185560" {
		t.Fatalf("desired: %v", desired)
	}

	// the next check-in: the new config and the temperature (rounded)
	res, m = a.rawSync(tok, syncBody("9C139E4E3C60", 0))
	if res.StatusCode != 200 {
		t.Fatalf("sync %d", res.StatusCode)
	}
	w, _ := m["weather"].(map[string]any)
	if w == nil || w["temp_c"] != 8.4 {
		t.Fatalf("weather: %v", m)
	}
	cfg := m["config"].(map[string]any)
	if cfg["lat"] != "44.775830" || cfg["lon"] != "17.185560" || cfg["place"] != "Banja Luka" {
		t.Fatalf("config: %v", cfg)
	}
	rev := int(num(m, "config_rev"))
	raw, _ := json.Marshal(m)
	t.Logf("answer: %s", raw)

	// served from the store until weather_poll (30 min) is up: no new fetch
	calls := om.calls.Load()
	time.Sleep(5100 * time.Millisecond) // the device bucket
	_, m = a.rawSync(tok, []byte(fmt.Sprintf(`{"device_id":"9C139E4E3C60","config_rev":%d,"config":{"place":"Banja Luka","lat":"44.775830","lon":"17.185560"}}`, rev)))
	if w, _ := m["weather"].(map[string]any); w == nil || w["temp_c"] != 8.4 || om.calls.Load() != calls {
		t.Fatalf("cached: %v (calls %d → %d)", m, calls, om.calls.Load())
	}
	d = a.ok(a.alice, "GET", path, nil)
	st := d["weather"].(map[string]any)
	if st["state"] != "ok" || st["source"] != "Open-Meteo" || st["temp_c"] != 8.4 || st["sent"] != true {
		t.Fatalf("status: %v", st)
	}
	if r := d["device"].(map[string]any)["readings"].(map[string]any); r["temp_c"] != 8.4 {
		t.Fatalf("readings: %v", r)
	}

	// weather_refresh fetches at once; a failure keeps the last good value
	om.temp.Store("")
	a.expect(201, a.alice, "POST", path+"/commands", map[string]any{"name": "weather_refresh"})
	waitFor(t, func() bool { return om.calls.Load() > calls })
	waitFor(t, func() bool { return !a.s.wx.inFlight(id) })
	d = a.ok(a.alice, "GET", path, nil)
	st = d["weather"].(map[string]any)
	if st["state"] != "error" || !strings.Contains(st["error"].(string), "down for a moment") || st["sent"] != true {
		t.Fatalf("status after a failure: %v", st)
	}
	time.Sleep(5100 * time.Millisecond)
	_, m = a.rawSync(tok, syncBody("9C139E4E3C60", rev))
	if w, _ := m["weather"].(map[string]any); w == nil || w["temp_c"] != 8.4 {
		t.Fatalf("last good value: %v", m)
	}

	// a name nobody knows: saved, the spot stays, and it says so
	d = a.ok(a.alice, "PUT", path+"/settings", map[string]any{"values": map[string]any{"place": "Nowhere Town"}})
	if n, _ := d["notice"].(map[string]any); n["level"] != "warn" || !strings.Contains(n["text"].(string), "stays for 44.7758, 17.1856") {
		t.Fatalf("notice: %v", d["notice"])
	}

	// the contract still holds
	if res, _ := a.rawSync("wrong-token-123", syncBody("9C139E4E3C60", rev)); res.StatusCode != 401 {
		t.Fatalf("wrong token: %d", res.StatusCode)
	}
	if res, _ := a.rawSync(tok, syncBody("AAAAAAAAAAAA", rev)); res.StatusCode != 404 {
		t.Fatalf("unknown device: %d", res.StatusCode)
	}
}

func TestServerWeatherNoSource(t *testing.T) {
	// Open-Meteo off and no Pocket Weather: valid answers, no "weather", a reason
	a := newApp(t, func(c *config.Config) { c.OpenMeteoURL, c.OpenMeteoGeocodingURL = "off", "off" })
	id, tok, _, _ := a.addClock(a.alice, "A1B2C3D4E5F6")
	path := fmt.Sprintf("/api/v1/devices/%d", id)
	a.ok(a.alice, "PUT", path+"/settings", map[string]any{"values": map[string]any{"place": "Banja Luka", "lat": "44.7722", "lon": "17.1910"}})
	res, m := a.rawSync(tok, syncBody("A1B2C3D4E5F6", 0))
	if res.StatusCode != 200 || m["time"] == nil {
		t.Fatalf("sync %d %v", res.StatusCode, m)
	}
	if _, has := m["weather"]; has {
		t.Fatalf("weather with no source: %v", m)
	}
	waitFor(t, func() bool { return !a.s.wx.inFlight(id) })
	st := a.ok(a.alice, "GET", path, nil)["weather"].(map[string]any)
	if st["state"] != "error" || !strings.Contains(st["error"].(string), "no weather source") {
		t.Fatalf("status: %v", st)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("timed out")
}
