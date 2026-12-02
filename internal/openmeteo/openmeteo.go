// Package openmeteo fetches the temperature now and finds towns by name from
// Open-Meteo (https://open-meteo.com: free, no API key). Pocket Devices uses
// it for a clock's outdoor temperature when Pocket Weather is not connected,
// and to find the coordinates of a town typed by hand.
package openmeteo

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
)

// Client talks to the forecast and geocoding APIs. An empty ForecastURL
// means Open-Meteo is switched off.
type Client struct {
	ForecastURL  string // https://api.open-meteo.com
	GeocodingURL string // https://geocoding-api.open-meteo.com
	UserAgent    string
	HTTP         *http.Client
}

// New makes a client; "off" (or empty) for a URL switches that part off.
func New(forecastURL, geocodingURL, userAgent string) *Client {
	clean := func(u string) string {
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		if strings.EqualFold(u, "off") {
			return ""
		}
		return u
	}
	return &Client{ForecastURL: clean(forecastURL), GeocodingURL: clean(geocodingURL), UserAgent: userAgent, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// On says whether temperatures can be fetched.
func (c *Client) On() bool { return c != nil && c.ForecastURL != "" }

// GeocodingOn says whether towns can be looked up.
func (c *Client) GeocodingOn() bool { return c != nil && c.GeocodingURL != "" }

func (c *Client) get(ctx context.Context, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		var e struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Reason != "" {
			return fmt.Errorf("Open-Meteo: HTTP %d: %s", res.StatusCode, e.Reason)
		}
		return fmt.Errorf("Open-Meteo: HTTP %d", res.StatusCode)
	}
	return json.Unmarshal(body, v)
}

// CurrentTemp is the air temperature at 2 m now, in °C.
func (c *Client) CurrentTemp(ctx context.Context, lat, lon float64) (float64, error) {
	if !c.On() {
		return 0, errors.New("Open-Meteo is switched off (OPEN_METEO_URL=off)")
	}
	q := url.Values{
		"latitude":         {strconv.FormatFloat(lat, 'f', 4, 64)},
		"longitude":        {strconv.FormatFloat(lon, 'f', 4, 64)},
		"current":          {"temperature_2m"},
		"temperature_unit": {"celsius"},
	}
	var out struct {
		Current struct {
			Temp *float64 `json:"temperature_2m"`
		} `json:"current"`
	}
	if err := c.get(ctx, c.ForecastURL+"/v1/forecast?"+q.Encode(), &out); err != nil {
		return 0, err
	}
	if out.Current.Temp == nil {
		return 0, errors.New("Open-Meteo gave no temperature")
	}
	return *out.Current.Temp, nil
}

// Place is a town found by name.
type Place struct {
	Name        string  `json:"name"`
	Region      string  `json:"region"`
	Country     string  `json:"country"`
	CountryCode string  `json:"country_code"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	Timezone    string  `json:"timezone"`
}

// Search finds towns by name (best first).
func (c *Client) Search(ctx context.Context, name string, count int) ([]Place, error) {
	if !c.GeocodingOn() {
		return nil, errors.New("town search is switched off (OPEN_METEO_GEOCODING_URL=off)")
	}
	q := url.Values{"name": {name}, "count": {strconv.Itoa(count)}, "language": {"en"}, "format": {"json"}}
	var out struct {
		Results []struct {
			Name        string  `json:"name"`
			Admin1      string  `json:"admin1"`
			Country     string  `json:"country"`
			CountryCode string  `json:"country_code"`
			Lat         float64 `json:"latitude"`
			Lon         float64 `json:"longitude"`
			Timezone    string  `json:"timezone"`
		} `json:"results"`
	}
	if err := c.get(ctx, c.GeocodingURL+"/v1/search?"+q.Encode(), &out); err != nil {
		return nil, err
	}
	ps := make([]Place, 0, len(out.Results))
	for _, r := range out.Results {
		ps = append(ps, Place{Name: r.Name, Region: r.Admin1, Country: r.Country, CountryCode: r.CountryCode, Lat: r.Lat, Lon: r.Lon, Timezone: r.Timezone})
	}
	return ps, nil
}
