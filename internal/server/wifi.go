package server

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/abjelosevic88/pocket-homelab-devices/internal/kinds"
	"github.com/abjelosevic88/pocket-homelab-devices/internal/store"
)

// ---- moving a device to another WiFi network ----
//
// A one-time operation, never an ordinary setting: the device may be moved
// at its own console or setup page, and the server must never push an old
// network back (it cannot even compare the password, the device reports
// "****"). ssid and pass go out once, together, with a new config_rev; the
// password is kept encrypted only until then. Later requests tell whether it
// worked: the device reports the new ssid (done), still the old one (failed:
// it refused, or the answer was lost), or another one (changed at the device).

const (
	wifiExpire      = 7 * 24 * time.Hour
	wifiUnconfirmed = 10 * time.Minute // the clock; a button may not be pressed for days
)

var reHex64 = regexp.MustCompile(`^[0-9A-Fa-f]{64}$`)

// checkWiFi validates a new network before it is accepted, so the device
// never takes one half and refuses the other.
func checkWiFi(ssid, pass string, open bool) error {
	if len(ssid) == 0 || len(ssid) > 32 {
		return fmt.Errorf("the network name is 1 to 32 bytes (this one is %d; letters like č or ž take 2)", len(ssid))
	}
	if strings.ContainsAny(ssid, "\x00\r\n\t") {
		return errors.New("the network name is one line without tabs")
	}
	if open {
		if pass != "" {
			return errors.New("an open network has no password")
		}
		return nil
	}
	switch {
	case pass == kinds.SecretMask:
		return errors.New("type the password itself")
	case reHex64.MatchString(pass):
		return nil // a 64-digit hex key (the PSK itself)
	case len(pass) < 8 || len(pass) > 63:
		return errors.New("the password is 8 to 63 characters (or a 64-digit hex key); for an open network tick “Open network”")
	case strings.ContainsAny(pass, "\x00\r\n"):
		return errors.New("the password is one line")
	}
	for _, r := range pass {
		if r < 0x20 || r > 0x7e {
			return errors.New("WiFi passwords use plain letters, digits and signs (no č, ž or emoji)")
		}
	}
	return nil
}

// ---- the password at rest ----

// wifiAEAD is AES-256-GCM with the key from WIFI_SECRET_KEY (base64, 32
// bytes) or DATA_DIR/wifi.key (made on first use, readable by this user only).
func (s *Server) wifiAEAD() (cipher.AEAD, error) {
	s.wifiKeyOnce.Do(func() {
		var key []byte
		if v := strings.TrimSpace(os.Getenv("WIFI_SECRET_KEY")); v != "" {
			k, err := base64.StdEncoding.DecodeString(v)
			if err != nil || len(k) != 32 {
				s.wifiKeyErr = errors.New("WIFI_SECRET_KEY is not 32 bytes of base64")
				return
			}
			key = k
		} else {
			p := filepath.Join(s.cfg.DataDir, "wifi.key")
			b, err := os.ReadFile(p)
			if err == nil && len(b) == 32 {
				key = b
			} else {
				key = make([]byte, 32)
				if _, err := rand.Read(key); err != nil {
					s.wifiKeyErr = err
					return
				}
				if err := os.MkdirAll(s.cfg.DataDir, 0o755); err != nil {
					s.wifiKeyErr = err
					return
				}
				if err := os.WriteFile(p, key, 0o600); err != nil {
					s.wifiKeyErr = err
					return
				}
			}
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			s.wifiKeyErr = err
			return
		}
		s.wifiKey, s.wifiKeyErr = cipher.NewGCM(block)
	})
	return s.wifiKey, s.wifiKeyErr
}

func (s *Server) sealPass(pass string, changeKey string) (string, error) {
	g, err := s.wifiAEAD()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(g.Seal(nonce, nonce, []byte(pass), []byte(changeKey))), nil
}

func (s *Server) openPass(enc string, changeKey string) (string, error) {
	g, err := s.wifiAEAD()
	if err != nil {
		return "", err
	}
	b, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(b) < g.NonceSize() {
		return "", errors.New("stored password unreadable")
	}
	p, err := g.Open(nil, b[:g.NonceSize()], b[g.NonceSize():], []byte(changeKey))
	if err != nil {
		return "", errors.New("stored password unreadable")
	}
	return string(p), nil
}

// the password is bound to its device and network name
func wifiAD(deviceID int64, ssid string) string { return fmt.Sprintf("wifi:%d:%s", deviceID, ssid) }

// ---- what the page shows ----

type wifiView struct {
	Supported bool            `json:"supported"`
	Can       bool            `json:"can"`
	WhyNot    string          `json:"why_not,omitempty"`
	Current   string          `json:"current_ssid"`
	Transport string          `json:"transport"` // https | http | "" (not known yet)
	MinFW     string          `json:"min_fw,omitempty"`
	FW        string          `json:"fw"`
	Presses   bool            `json:"presses"`
	Change    *wifiChangeView `json:"change"`
}

type wifiChangeView struct {
	*store.WiFiChange
	Shown string `json:"shown"` // waiting | sent | done | failed | unconfirmed | cancelled | expired | replaced
}

func currentSSID(d *store.Device) string {
	if v := d.Reported["ssid"]; v != "" {
		return v
	}
	var st struct {
		WiFi struct {
			SSID string `json:"ssid"`
		} `json:"wifi"`
	}
	_ = json.Unmarshal(d.Status, &st)
	return st.WiFi.SSID
}

func transportOf(base string) string {
	switch {
	case strings.HasPrefix(base, "https://"):
		return "https"
	case strings.HasPrefix(base, "http://"):
		return "http"
	}
	return ""
}

// wifiWhyNot says why this device cannot be moved now ("" = it can).
func wifiWhyNot(d *store.Device, k *kinds.Kind) string {
	if k.WiFiChange == nil {
		return "this kind of device cannot be moved to another network from here"
	}
	if d.LastSeenAt == "" {
		return "it has not called in yet"
	}
	_, fw := otaOf(d.Status)
	if min := k.WiFiChange.MinFW; min != "" {
		c, ok := compareVersions(fw, min)
		if !ok || c < 0 {
			if fw == "" {
				fw = "an unknown version"
			}
			return fmt.Sprintf("it needs firmware %s or newer to switch networks reliably; it runs %s", min, fw)
		}
	}
	return ""
}

func (s *Server) wifiViewOf(ctx context.Context, d *store.Device, k *kinds.Kind, now time.Time) wifiView {
	_, fw := otaOf(d.Status)
	v := wifiView{Supported: k.WiFiChange != nil, Current: currentSSID(d), Transport: transportOf(d.LastBase), FW: fw, Presses: k.Presses}
	if k.WiFiChange != nil {
		v.MinFW = k.WiFiChange.MinFW
	}
	v.WhyNot = wifiWhyNot(d, k)
	v.Can = v.WhyNot == ""
	if c, err := s.store.LastWiFiChange(ctx, d.ID); err == nil {
		cv := &wifiChangeView{WiFiChange: c, Shown: c.State}
		if c.State == "sent" && !k.Presses && c.SentAt != "" {
			sent, err1 := time.Parse(time.RFC3339Nano, c.SentAt)
			seen, err2 := time.Parse(time.RFC3339Nano, d.LastSeenAt)
			if err1 == nil && now.Sub(sent) > wifiUnconfirmed && (err2 != nil || !seen.After(sent)) {
				cv.Shown = "unconfirmed"
			}
		}
		v.Change = cv
	}
	return v
}

// ---- the API ----

func (s *Server) wifiDevice(w http.ResponseWriter, r *http.Request) (*store.Device, *kinds.Kind, bool) {
	ctx := r.Context()
	if linkApp(ctx) != "" {
		writeErr(w, http.StatusForbidden, "only you can move a device to another network, not a linked app")
		return nil, nil, false
	}
	d, err := s.store.GetDevice(ctx, actorID(ctx), idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "device")
		return nil, nil, false
	}
	k, ok := kinds.Get(d.Kind)
	if !ok {
		writeErr(w, http.StatusBadRequest, "unknown kind of device")
		return nil, nil, false
	}
	return d, k, true
}

func (s *Server) handleGetWiFi(w http.ResponseWriter, r *http.Request) {
	d, k, ok := s.wifiDevice(w, r)
	if !ok {
		return
	}
	s.expireWiFi(r.Context())
	writeJSON(w, http.StatusOK, s.wifiViewOf(r.Context(), d, k, time.Now()))
}

// handlePostWiFi: {"ssid", "pass", "open": bool, "confirm": true, "insecure_ok": bool}.
func (s *Server) handlePostWiFi(w http.ResponseWriter, r *http.Request) {
	d, k, ok := s.wifiDevice(w, r)
	if !ok {
		return
	}
	var in struct {
		SSID       string `json:"ssid"`
		Pass       string `json:"pass"`
		Open       bool   `json:"open"`
		Confirm    bool   `json:"confirm"`
		InsecureOK bool   `json:"insecure_ok"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if why := wifiWhyNot(d, k); why != "" {
		writeErr(w, http.StatusConflict, d.Name+": "+why)
		return
	}
	if err := checkWiFi(in.SSID, in.Pass, in.Open); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !in.Confirm {
		writeErr(w, http.StatusBadRequest, "please confirm: a wrong name or password disconnects the device, and then somebody has to be at it")
		return
	}
	if transportOf(d.LastBase) == "http" && !in.InsecureOK {
		writeErr(w, http.StatusBadRequest, "this device talks to the server over plain http: the password would cross your network readable. Confirm that you accept it (insecure_ok)")
		return
	}
	ctx := r.Context()
	c := &store.WiFiChange{SSID: in.SSID, OldSSID: currentSSID(d), Open: in.Open, Actor: actorName(ctx)}
	enc, err := s.sealPass(in.Pass, wifiAD(d.ID, in.SSID))
	if err != nil {
		s.log.Error("wifi: cannot encrypt", "err", err)
		writeErr(w, http.StatusInternalServerError, "cannot keep the password safely right now")
		return
	}
	c.PassEnc = enc
	if err := s.store.CreateWiFiChange(ctx, d.UserID, d.ID, c); err != nil {
		s.fail(w, err, "wifi change")
		return
	}
	s.demoNudge(d.ID)
	d, _ = s.store.GetDevice(ctx, d.UserID, d.ID)
	writeJSON(w, http.StatusCreated, s.wifiViewOf(ctx, d, k, time.Now()))
}

// handleDeleteWiFi cancels a change that was not sent yet.
func (s *Server) handleDeleteWiFi(w http.ResponseWriter, r *http.Request) {
	d, k, ok := s.wifiDevice(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	c, err := s.store.OpenWiFiChange(ctx, d.ID)
	if err != nil || c.State != "waiting" {
		writeErr(w, http.StatusConflict, "nothing waiting to cancel (a change already sent cannot be taken back)")
		return
	}
	if err := s.store.EndWiFiChange(ctx, d.UserID, c, "cancelled", "", actorName(ctx)); err != nil {
		s.fail(w, err, "wifi change")
		return
	}
	writeJSON(w, http.StatusOK, s.wifiViewOf(ctx, d, k, time.Now()))
}

func (s *Server) expireWiFi(ctx context.Context) {
	if n, err := s.store.ExpireWiFiChanges(ctx, time.Now().Add(-wifiExpire).UTC().Format(time.RFC3339Nano)); err == nil && n > 0 {
		s.log.Info("wifi changes expired", "n", n)
	}
}

// ---- on a sync ----

// wifiOnSync settles a change that went out (from what this request reports)
// or puts a waiting one into the answer, once. out.Config / out.ConfigRev are
// changed in place.
func (s *Server) wifiOnSync(ctx context.Context, d *store.Device, k *kinds.Kind, req syncReq, out *store.SyncOut, base string, now time.Time) {
	c, err := s.store.OpenWiFiChange(ctx, d.ID)
	if err != nil {
		return
	}
	switch c.State {
	case "sent":
		state, reason := settleWiFi(c, req)
		if state != "" {
			_ = s.store.EndWiFiChange(ctx, d.UserID, c, state, reason, "device")
		}
	case "waiting":
		if now.Sub(parseTime(c.Created)) > wifiExpire {
			_ = s.store.EndWiFiChange(ctx, d.UserID, c, "expired", "not sent within 7 days", "server")
			return
		}
		if wifiWhyNot(d, k) != "" {
			return // e.g. the firmware went back below the minimum: keep it waiting
		}
		pass, err := s.openPass(c.PassEnc, wifiAD(d.ID, c.SSID))
		if err != nil {
			_ = s.store.EndWiFiChange(ctx, d.UserID, c, "failed", "the stored password could not be read; send it again", "server")
			return
		}
		if out.ConfigRev <= req.ConfigRev {
			// the device is level with (or ahead of) the server: a revision of its own
			rev, err := s.store.BumpDesiredRev(ctx, d.ID, req.ConfigRev+1)
			if err != nil {
				return
			}
			out.ConfigRev = rev
		}
		c.Rev = max(c.Rev, out.ConfigRev)
		if err := s.store.SetWiFiRev(ctx, c.ID, c.Rev); err != nil {
			return
		}
		if out.Config == nil {
			out.Config = map[string]string{}
		}
		out.Config["ssid"], out.Config["pass"] = c.SSID, pass
		if err := s.store.MarkWiFiSent(ctx, d.UserID, c, transportOf(base) == "http"); err != nil {
			delete(out.Config, "ssid")
			delete(out.Config, "pass")
		}
	}
}

// settleWiFi decides a sent change from a later request ("" = not yet).
func settleWiFi(c *store.WiFiChange, req syncReq) (string, string) {
	for _, key := range []string{"ssid", "pass"} {
		if why, ok := req.ConfigErrors[key]; ok {
			return "failed", fmt.Sprintf("the device refused %s: %s", key, why)
		}
	}
	if req.Config == nil {
		return "", ""
	}
	has := req.Config["ssid"]
	passOnly := c.SSID == c.OldSSID
	switch {
	case has == c.SSID && !passOnly:
		// the clock reports config_rev 0 after a restart: then the name alone counts
		if req.ConfigRev >= c.Rev || req.ConfigRev == 0 {
			return "done", ""
		}
		return "", ""
	case has == c.SSID && passOnly:
		if req.ConfigRev >= c.Rev {
			return "done", ""
		}
		if req.ConfigRev == 0 {
			return "", "" // restarted: cannot tell yet
		}
		return "failed", "the device did not take the new password (the answer may have been lost); send it again"
	case has == c.OldSSID:
		return "failed", "the device is still on " + c.OldSSID + " (it refused the change, or the answer was lost); send it again"
	default:
		return "failed", "the network was changed at the device (now " + has + "); left as it is"
	}
}

func parseTime(v string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, v)
	return t
}
