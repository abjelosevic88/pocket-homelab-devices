// Package pocket talks to sibling Pocket apps (Pocket Weather: your places
// and place search, for a clock's weather place and time zone).
package pocket

import (
	"bytes"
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

// Client is a bearer-token JSON client for one Pocket app.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// New creates a client.
func New(baseURL, token string, timeout time.Duration) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), Token: token, HTTP: &http.Client{Timeout: timeout}}
}

// Configured reports whether URL and token are set.
func (c *Client) Configured() bool { return c != nil && c.BaseURL != "" && c.Token != "" }

// ErrNotFound is a 404 from the sibling app.
var ErrNotFound = errors.New("not found")

func (c *Client) do(ctx context.Context, method, path string, q url.Values, body any, v any) error {
	if !c.Configured() {
		return errors.New("not configured")
	}
	u := c.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return errors.New("token rejected (401)")
	}
	if res.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 2000))
		_ = json.Unmarshal(b, &e)
		if e.Error != "" {
			return fmt.Errorf("HTTP %d: %s", res.StatusCode, e.Error)
		}
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	if v == nil || res.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(v)
}

// Health is the connection test for any Pocket app: /healthz plus a token check.
func (c *Client) Health(ctx context.Context) (string, error) {
	var out struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	if !c.Configured() {
		return "", errors.New("not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/healthz", nil)
	if err != nil {
		return "", err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", res.StatusCode)
	}
	_ = json.NewDecoder(res.Body).Decode(&out)
	var me map[string]any
	if err := c.do(ctx, http.MethodGet, "/api/v1/auth/me", nil, nil, &me); err != nil {
		return out.Version, err
	}
	return out.Version, nil
}

// ---------------- Pocket Weather ----------------

// Place is a place in Pocket Weather (one of yours, or a search hit).
type Place struct {
	ID          int64   `json:"id,omitempty"`
	Name        string  `json:"name"`
	Region      string  `json:"region"`
	Country     string  `json:"country"`
	CountryCode string  `json:"country_code"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	Timezone    string  `json:"timezone"`
	IsHome      bool    `json:"is_home,omitempty"`
}

// Places lists the person's places.
func (c *Client) Places(ctx context.Context) ([]Place, error) {
	var out []Place
	if err := c.do(ctx, "GET", "/api/v1/locations", nil, nil, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []Place{}
	}
	return out, nil
}

// SearchPlaces finds places by name.
func (c *Client) SearchPlaces(ctx context.Context, q string) ([]Place, error) {
	var out []Place
	if err := c.do(ctx, "GET", "/api/v1/search", url.Values{"q": {q}, "count": {"8"}}, nil, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []Place{}
	}
	return out, nil
}

// CurrentTemp is the temperature now (°C) at a spot, from Pocket Weather's
// forecast (?lat=&lon=; Pocket Weather caches it and keeps °C in its API).
func (c *Client) CurrentTemp(ctx context.Context, lat, lon float64) (float64, error) {
	var out struct {
		Now struct {
			Temp *float64 `json:"temp"`
		} `json:"now"`
	}
	q := url.Values{"lat": {strconv.FormatFloat(lat, 'f', 4, 64)}, "lon": {strconv.FormatFloat(lon, 'f', 4, 64)}, "hours": {"1"}}
	if err := c.do(ctx, "GET", "/api/v1/forecast", q, nil, &out); err != nil {
		return 0, err
	}
	if out.Now.Temp == nil {
		return 0, errors.New("Pocket Weather has no temperature for this spot")
	}
	return *out.Now.Temp, nil
}
