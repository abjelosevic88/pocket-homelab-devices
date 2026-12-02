package server

import (
	"context"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/abjelosevic88/pocket-homelab-devices/internal/kinds"
	"github.com/abjelosevic88/pocket-homelab-devices/internal/pocket"
	"github.com/abjelosevic88/pocket-homelab-devices/internal/store"
)

// ---- the outdoor temperature for devices that take it from here ----
//
// A kind with "server_weather" (the NTP Clock) does no weather request of its
// own: the server fetches the temperature for the device's place (settings
// lat / lon) about every weather_poll minutes and puts the last good value in
// every sync answer as "weather": {"temp_c": 8.4}. The source is the owner's
// Pocket Weather when it is connected (Core link or direct URL + token), else
// Open-Meteo (no key). Fetches happen when the device checks in and is due,
// when "weather_refresh" is queued and when the place changes; a device that
// is not checking in costs nothing.

const (
	wxWaitFirst  = 4 * time.Second // a check-in with no value yet waits this long for the first fetch
	wxFetchLimit = 20 * time.Second
	wxRetry      = 2 * time.Minute // after a failed fetch (or weather_poll when shorter)
)

// wxFeed holds the fetches in flight and the refreshes asked for.
type wxFeed struct {
	mu      sync.Mutex
	busy    map[int64]chan struct{} // closed when the fetch ends
	refresh map[int64]bool
}

func newWxFeed() *wxFeed {
	return &wxFeed{busy: map[int64]chan struct{}{}, refresh: map[int64]bool{}}
}

// wxSpot is where a device wants its temperature for, from the settings set
// here, else what the device reported.
type wxSpot struct {
	place    string
	lat, lon float64
	ok       bool // coordinates set (not the 0, 0 default)
	poll     time.Duration
}

func (s *Server) wxSpotOf(ctx context.Context, d *store.Device, reported map[string]string) wxSpot {
	desired, _ := s.store.Desired(ctx, d.UserID, d.ID)
	get := func(key string) string {
		if v, ok := desired[key]; ok {
			return v.Value
		}
		return reported[key]
	}
	sp := wxSpot{place: get("place"), poll: 30 * time.Minute}
	if n, err := strconv.Atoi(strings.TrimSpace(get("weather_poll"))); err == nil && n >= 5 && n <= 1440 {
		sp.poll = time.Duration(n) * time.Minute
	}
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(get("lat")), 64)
	lon, err2 := strconv.ParseFloat(strings.TrimSpace(get("lon")), 64)
	if err1 == nil && err2 == nil && !(lat == 0 && lon == 0) && math.Abs(lat) <= 90 && math.Abs(lon) <= 180 {
		sp.lat, sp.lon, sp.ok = lat, lon, true
	}
	return sp
}

// sameSpot: the stored value is for these coordinates (about 100 m).
func sameSpot(w store.DeviceWeather, sp wxSpot) bool {
	return w.Lat != nil && w.Lon != nil && math.Abs(*w.Lat-sp.lat) < 0.001 && math.Abs(*w.Lon-sp.lon) < 0.001
}

func parseAt(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}

// wxServable: the stored value may go to the device (same spot, at most
// three weather_poll intervals old: the clock keeps a value that long too).
func wxServable(w store.DeviceWeather, sp wxSpot, now time.Time) bool {
	if w.TempC == nil || !sp.ok || !sameSpot(w, sp) {
		return false
	}
	at, ok := parseAt(w.FetchedAt)
	return ok && now.Sub(at) <= 3*sp.poll
}

// wxDue: time to fetch again.
func (f *wxFeed) due(id int64, w store.DeviceWeather, sp wxSpot, now time.Time) bool {
	if !sp.ok {
		return false
	}
	f.mu.Lock()
	refresh := f.refresh[id]
	f.mu.Unlock()
	if refresh {
		return true
	}
	if tried, ok := parseAt(w.TriedAt); ok {
		fetched, _ := parseAt(w.FetchedAt)
		if tried.After(fetched) { // the last try failed: wait a little
			retry := wxRetry
			if sp.poll < retry {
				retry = sp.poll
			}
			if now.Sub(tried) < retry {
				return false
			}
		}
	}
	if w.TempC == nil || !sameSpot(w, sp) {
		return true
	}
	at, ok := parseAt(w.FetchedAt)
	return !ok || now.Sub(at) >= sp.poll
}

func (f *wxFeed) inFlight(id int64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.busy[id]
	return ok
}

// wxStart starts a fetch for a device (or joins the one in flight) and
// returns a channel closed when it ends.
func (s *Server) wxStart(d *store.Device, sp wxSpot) <-chan struct{} {
	s.wx.mu.Lock()
	if ch, ok := s.wx.busy[d.ID]; ok {
		s.wx.mu.Unlock()
		return ch
	}
	ch := make(chan struct{})
	s.wx.busy[d.ID] = ch
	delete(s.wx.refresh, d.ID)
	s.wx.mu.Unlock()
	go func() {
		defer func() {
			s.wx.mu.Lock()
			delete(s.wx.busy, d.ID)
			s.wx.mu.Unlock()
			close(ch)
		}()
		ctx, cancel := context.WithTimeout(context.Background(), wxFetchLimit)
		defer cancel()
		s.wxFetch(ctx, d, sp)
	}()
	return ch
}

// wxKick fetches now (weather_refresh, a new place); a device with no
// coordinates keeps the request until it has some.
func (s *Server) wxKick(ctx context.Context, d *store.Device) {
	k, ok := kinds.Get(d.Kind)
	if !ok || !k.ServerWeather || d.Demo {
		return
	}
	s.wx.mu.Lock()
	s.wx.refresh[d.ID] = true
	s.wx.mu.Unlock()
	if sp := s.wxSpotOf(ctx, d, d.Reported); sp.ok {
		s.wxStart(d, sp)
	}
}

// wxFetch asks the owner's Pocket Weather, else Open-Meteo, and stores the
// result: a new value, or the error next to the last good value.
func (s *Server) wxFetch(ctx context.Context, d *store.Device, sp wxSpot) {
	w, _ := s.store.Weather(ctx, d.ID)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	w.TriedAt = now
	var errs []string
	temp, source := 0.0, ""
	sib, cerr := s.clients(ctx, d.UserID).conn(ctx, appWeather, scopeWeatherRead)
	switch {
	case cerr == nil:
		if t, err := sib.client.CurrentTemp(ctx, sp.lat, sp.lon); err == nil {
			temp, source = t, "Pocket Weather"
		} else {
			errs = append(errs, "Pocket Weather: "+err.Error())
		}
	case !isNotConnected(cerr):
		errs = append(errs, cerr.Error())
	}
	if source == "" && s.om.On() {
		if t, err := s.om.CurrentTemp(ctx, sp.lat, sp.lon); err == nil {
			temp, source = t, "Open-Meteo"
		} else {
			errs = append(errs, err.Error())
		}
	}
	if source == "" && len(errs) == 0 {
		why := "Pocket Weather is not connected"
		if cerr != nil {
			why = cerr.Error()
		}
		errs = append(errs, "no weather source: "+why+", and Open-Meteo is switched off (OPEN_METEO_URL=off)")
	}
	if source != "" {
		v := math.Round(temp*10) / 10
		lat, lon := sp.lat, sp.lon
		w.TempC, w.FetchedAt, w.Source, w.Place, w.Lat, w.Lon = &v, now, source, sp.place, &lat, &lon
		w.Error, w.ErrorAt = "", ""
		if len(errs) > 0 { // Pocket Weather failed, Open-Meteo stood in
			w.Error, w.ErrorAt = strings.Join(errs, "; ")+" (used Open-Meteo)", now
		}
	} else {
		w.Error, w.ErrorAt = strings.Join(errs, "; "), now
		s.log.Warn("weather", "device", d.HWID, "err", w.Error)
	}
	if err := s.store.PutWeather(ctx, d.ID, w); err != nil {
		s.log.Warn("weather: store", "device", d.HWID, "err", err)
	}
}

// weatherFor is the temperature for a device's sync answer (nil = leave
// "weather" out). It starts a fetch when one is due; with no value at all
// yet it waits a few seconds for it.
func (s *Server) weatherFor(ctx context.Context, d *store.Device, k *kinds.Kind, reported map[string]string) *float64 {
	if !k.ServerWeather || d.Demo {
		return nil
	}
	sp := s.wxSpotOf(ctx, d, reported)
	if !sp.ok {
		return nil
	}
	now := time.Now()
	w, err := s.store.Weather(ctx, d.ID)
	if err != nil {
		s.log.Warn("weather: read", "device", d.HWID, "err", err)
	}
	if s.wx.due(d.ID, w, sp, now) {
		ch := s.wxStart(d, sp)
		if !wxServable(w, sp, now) {
			select {
			case <-ch:
				w, _ = s.store.Weather(ctx, d.ID)
			case <-time.After(wxWaitFirst):
			case <-ctx.Done():
			}
		}
	}
	if !wxServable(w, sp, now) {
		return nil
	}
	return w.TempC
}

// wxServed is the value the device gets now, without fetching (for the
// device's readings on the page).
func (s *Server) wxServed(ctx context.Context, d *store.Device, k *kinds.Kind) (float64, bool) {
	if !k.ServerWeather || d.Demo {
		return 0, false
	}
	sp := s.wxSpotOf(ctx, d, d.Reported)
	w, _ := s.store.Weather(ctx, d.ID)
	if !wxServable(w, sp, time.Now()) {
		return 0, false
	}
	return *w.TempC, true
}

// weatherStatus tells the device page what the server does about the
// temperature and why it is empty.
func (s *Server) weatherStatus(ctx context.Context, d *store.Device, k *kinds.Kind) map[string]any {
	if !k.ServerWeather {
		return nil
	}
	sp := s.wxSpotOf(ctx, d, d.Reported)
	w, _ := s.store.Weather(ctx, d.ID)
	now := time.Now()
	out := map[string]any{
		"place": sp.place, "has_coords": sp.ok, "poll_min": int(sp.poll / time.Minute),
		"temp_c": w.TempC, "fetched_at": w.FetchedAt, "source": w.Source, "error": w.Error, "error_at": w.ErrorAt, "tried_at": w.TriedAt,
		"busy": s.wx.inFlight(d.ID), "sent": wxServable(w, sp, now),
	}
	if sp.ok {
		out["lat"], out["lon"] = sp.lat, sp.lon
	}
	if at, ok := parseAt(w.FetchedAt); ok {
		out["age_s"] = int64(now.Sub(at) / time.Second)
	}
	state := "ok"
	switch {
	case d.Demo:
		state = "demo"
	case !sp.ok:
		state = "no_place"
	case wxServable(w, sp, now):
		errAt, _ := parseAt(w.ErrorAt)
		fetched, _ := parseAt(w.FetchedAt)
		if w.Error != "" && errAt.After(fetched) {
			state = "error" // still serving the last good value
		}
	case w.Error != "":
		state = "error"
	case w.TempC != nil:
		state = "old" // for another place, or older than 3 × weather_poll: fetched at the next check-in
	default:
		state = "waiting"
	}
	out["state"] = state
	return out
}

// ---- finding a place by name ----

// searchPlaces finds towns in the person's Pocket Weather, else Open-Meteo.
func (s *Server) searchPlaces(ctx context.Context, uid int64, q string, count int) ([]pocket.Place, string, error) {
	sib, cerr := s.clients(ctx, uid).conn(ctx, appWeather, scopeWeatherRead)
	if cerr == nil {
		if ps, err := sib.client.SearchPlaces(ctx, q); err == nil {
			return ps, "Pocket Weather", nil
		} else if !s.om.GeocodingOn() {
			return nil, "Pocket Weather", err
		}
	} else if !s.om.GeocodingOn() {
		return nil, "", cerr
	}
	hits, err := s.om.Search(ctx, q, count)
	if err != nil {
		return nil, "Open-Meteo", err
	}
	ps := make([]pocket.Place, 0, len(hits))
	for _, h := range hits {
		ps = append(ps, pocket.Place{Name: h.Name, Region: h.Region, Country: h.Country, CountryCode: h.CountryCode, Lat: h.Lat, Lon: h.Lon, Timezone: h.Timezone})
	}
	return ps, "Open-Meteo", nil
}

// geocodePlace fills lat / lon when "place" changes without coordinates:
// the first town found, or a notice saying why the temperature will stay
// empty. values are the normalized settings about to be saved.
func (s *Server) geocodePlace(ctx context.Context, d *store.Device, k *kinds.Kind, values map[string]string, given map[string]any) (notice map[string]string) {
	place, ok := values["place"]
	if !ok || !k.ServerWeather {
		return nil
	}
	if _, ok := given["lat"]; ok {
		return nil
	}
	if _, ok := given["lon"]; ok {
		return nil
	}
	sp := s.wxSpotOf(ctx, d, d.Reported)
	if strings.TrimSpace(place) == "" || place == sp.place {
		return nil
	}
	gctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	ps, via, err := s.searchPlaces(gctx, d.UserID, place, 1)
	if err == nil && len(ps) > 0 {
		latS, lonS := "", ""
		if st, ok := k.Setting("lat"); ok {
			latS, _ = st.Normalize(strconv.FormatFloat(ps[0].Lat, 'f', 6, 64))
		}
		if st, ok := k.Setting("lon"); ok {
			lonS, _ = st.Normalize(strconv.FormatFloat(ps[0].Lon, 'f', 6, 64))
		}
		if latS != "" && lonS != "" {
			values["lat"], values["lon"] = latS, lonS
			where := strings.Join(nonEmpty(ps[0].Name, ps[0].Region, ps[0].Country), ", ")
			return map[string]string{"level": "ok", "text": "Found " + where + " (" + via + "): " + coordText(ps[0].Lat, ps[0].Lon) + ". The temperature follows at the next check-in."}
		}
	}
	why := "found no town called “" + place + "”"
	if err != nil {
		why = "could not look up “" + place + "”: " + err.Error()
	}
	if sp.ok {
		return map[string]string{"level": "warn", "text": "Saved the name, but " + why + ". The temperature stays for " + coordText(sp.lat, sp.lon) + ". Use Pick a place to change the spot."}
	}
	return map[string]string{"level": "warn", "text": "Saved the name, but " + why + ", so the clock gets no temperature yet. Use Pick a place, or type the latitude and longitude."}
}

func coordText(lat, lon float64) string {
	return strconv.FormatFloat(lat, 'f', 4, 64) + ", " + strconv.FormatFloat(lon, 'f', 4, 64)
}

func nonEmpty(ss ...string) []string {
	out := make([]string, 0, len(ss))
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
