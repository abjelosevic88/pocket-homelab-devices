package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/abjelosevic88/pocket-homelab-devices/internal/kinds"
	"github.com/abjelosevic88/pocket-homelab-devices/internal/store"
)

// ---- firmware updates (OTA) ----
//
// A release is <name>.bin + <name>.bin.sig, made and signed on the owner's
// PC. The server keeps both byte for byte, serves them without login at
// /fw/<name>.bin(.sig) and tells a device where to fetch them with the
// command ota_update. The device checks the signature with the key built into
// its firmware: the server has no key and verifies nothing.

const (
	maxFirmwareBin = 1992294 // 1.9 MiB: the clock's app slot
	espImageMagic  = 0xE9
	// esp_app_desc_t follows the 24-byte image header and the 8-byte header
	// of the first segment: magic word at 32, version[32] at 48, project_name[32] at 80
	appDescOffset = 32
	appDescMagic  = 0xABCD5432
)

var (
	reFirmwareName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$`)
	reBase64       = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)
	reHostPort     = regexp.MustCompile(`^[A-Za-z0-9.-]+(:[0-9]{1,5})?$|^\[[0-9A-Fa-f:.]+\](:[0-9]{1,5})?$`)
	reVersionNums  = regexp.MustCompile(`\d+(?:\.\d+)*`)
)

func (s *Server) firmwareDir() string { return filepath.Join(s.cfg.DataDir, "firmware") }

// readAppDesc reads the version and project name of an ESP-IDF app image.
func readAppDesc(bin []byte) (version, project string, err error) {
	if len(bin) == 0 || bin[0] != espImageMagic {
		return "", "", errors.New("the .bin does not start with 0xE9: not an ESP32 app image")
	}
	if len(bin) > maxFirmwareBin {
		return "", "", fmt.Errorf("the .bin is %s, at most 1.9 MiB fits the clock", humanBytes(int64(len(bin))))
	}
	if len(bin) < 112 {
		return "", "", errors.New("the .bin is too short for an app image")
	}
	magic := uint32(bin[appDescOffset]) | uint32(bin[appDescOffset+1])<<8 | uint32(bin[appDescOffset+2])<<16 | uint32(bin[appDescOffset+3])<<24
	if magic != appDescMagic {
		return "", "", errors.New("no ESP-IDF app description at byte 32: not an app image")
	}
	cstr := func(b []byte) string {
		if i := bytes.IndexByte(b, 0); i >= 0 {
			b = b[:i]
		}
		return string(b)
	}
	version = strings.TrimSpace(cstr(bin[48:80]))
	project = strings.TrimSpace(cstr(bin[80:112]))
	if version == "" || !printable(version) {
		return "", "", errors.New("no readable version in the app description (byte 48)")
	}
	if !printable(project) {
		project = ""
	}
	return version, project, nil
}

func printable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r > 0x7e {
			return false
		}
	}
	return true
}

// checkSig: one line of base64, 90 to 100 characters (a trailing newline is fine).
func checkSig(sig []byte) error {
	line := strings.TrimRight(string(sig), "\r\n")
	if strings.ContainsAny(line, "\r\n") {
		return errors.New("the .sig must be one line")
	}
	if n := len(line); n < 90 || n > 100 {
		return fmt.Errorf("the .sig has %d characters, a signature has 90 to 100", n)
	}
	if !reBase64.MatchString(line) {
		return errors.New("the .sig is not base64")
	}
	if _, err := base64.StdEncoding.DecodeString(line); err != nil {
		return errors.New("the .sig is not valid base64")
	}
	return nil
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.2f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}

// compareVersions compares the numbers of two versions ("0.1.2", "v0.1.10-dirty").
// ok is false when either has no numbers.
func compareVersions(a, b string) (cmp int, ok bool) {
	pa, pb := reVersionNums.FindString(a), reVersionNums.FindString(b)
	if pa == "" || pb == "" {
		return 0, false
	}
	xa, xb := strings.Split(pa, "."), strings.Split(pb, ".")
	for i := 0; i < max(len(xa), len(xb)); i++ {
		var na, nb int
		if i < len(xa) {
			na, _ = strconv.Atoi(xa[i])
		}
		if i < len(xb) {
			nb, _ = strconv.Atoi(xb[i])
		}
		if na != nb {
			if na < nb {
				return -1, true
			}
			return 1, true
		}
	}
	return 0, true
}

// requestBase is scheme://host as the caller addressed this server (the
// Host header; a proxy's X-Forwarded-Proto / -Host win). "" when it looks wrong.
func requestBase(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if p := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0])); p == "http" || p == "https" {
		scheme = p
	}
	host := r.Host
	if h := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); h != "" {
		host = h
	}
	if !reHostPort.MatchString(host) {
		return ""
	}
	return scheme + "://" + host
}

// ---- the store (admin) ----

// handleListFirmware lists the releases, of one kind with ?kind=.
func (s *Server) handleListFirmware(w http.ResponseWriter, r *http.Request) {
	fs, err := s.store.ListFirmware(r.Context())
	if err != nil {
		s.fail(w, err, "firmware")
		return
	}
	if k := r.URL.Query().Get("kind"); k != "" {
		out := []store.Firmware{}
		for _, f := range fs {
			if f.Kind == k {
				out = append(out, f)
			}
		}
		fs = out
	}
	writeJSON(w, http.StatusOK, fs)
}

// otaKind is the kind a release is for: the form field "kind" (a kind that
// updates itself), or the only such kind when there is one.
func otaKind(id string) (*kinds.Kind, error) {
	var ota []*kinds.Kind
	for _, k := range kinds.All() {
		if k.OTA {
			ota = append(ota, k)
		}
	}
	if id == "" {
		if len(ota) == 1 {
			return ota[0], nil
		}
		return nil, errors.New("say which kind of device the firmware is for (kind)")
	}
	k, ok := kinds.Get(id)
	if !ok || !k.OTA {
		return nil, fmt.Errorf("%q is not a kind of device that updates itself", id)
	}
	return k, nil
}

func (s *Server) handleUploadFirmware(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "send the two files <name>.bin and <name>.bin.sig (together at most 4 MiB)")
		return
	}
	k, err := otaKind(strings.TrimSpace(r.FormValue("kind")))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var binH, sigH *multipart.FileHeader
	n := 0
	for _, hs := range r.MultipartForm.File {
		for _, h := range hs {
			n++
			switch name := filepath.Base(h.Filename); {
			case strings.HasSuffix(name, ".bin.sig"):
				sigH = h
			case strings.HasSuffix(name, ".bin"):
				binH = h
			}
		}
	}
	switch {
	case binH == nil && sigH == nil:
		writeErr(w, http.StatusBadRequest, "choose the two files <name>.bin and <name>.bin.sig")
		return
	case binH == nil:
		writeErr(w, http.StatusBadRequest, "the .bin is missing: choose <name>.bin together with <name>.bin.sig")
		return
	case sigH == nil:
		writeErr(w, http.StatusBadRequest, "the .sig is missing: choose <name>.bin.sig together with <name>.bin (scripts/ota-sign.py makes it)")
		return
	case n != 2:
		writeErr(w, http.StatusBadRequest, "send exactly two files, <name>.bin and <name>.bin.sig")
		return
	}
	name := strings.TrimSuffix(filepath.Base(binH.Filename), ".bin")
	if filepath.Base(sigH.Filename) != name+".bin.sig" {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("the names do not match: %s needs %s.bin.sig", filepath.Base(binH.Filename), name))
		return
	}
	if !reFirmwareName.MatchString(name) {
		writeErr(w, http.StatusBadRequest, "a file name of letters, digits, dot, dash and underscore (at most 80)")
		return
	}
	read := func(h *multipart.FileHeader) ([]byte, error) {
		f, err := h.Open()
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return io.ReadAll(io.LimitReader(f, maxFirmwareBin+1))
	}
	bin, err := read(binH)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "cannot read the .bin")
		return
	}
	sig, err := read(sigH)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "cannot read the .sig")
		return
	}
	version, project, err := readAppDesc(bin)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := checkSig(sig); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	if _, err := s.store.FirmwareByName(ctx, name); err == nil {
		writeErr(w, http.StatusConflict, name+".bin is already stored: a release never changes; delete it first or give the new one another name")
		return
	}
	dir := s.firmwareDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.fail(w, err, "firmware folder")
		return
	}
	binPath, sigPath := filepath.Join(dir, name+".bin"), filepath.Join(dir, name+".bin.sig")
	if err := writeFileAtomic(binPath, bin); err != nil {
		s.fail(w, err, "save firmware")
		return
	}
	if err := writeFileAtomic(sigPath, sig); err != nil {
		_ = os.Remove(binPath)
		s.fail(w, err, "save signature")
		return
	}
	sum := sha256.Sum256(bin)
	f := &store.Firmware{Kind: k.ID, Name: name, Version: version, Project: project, Size: int64(len(bin)), SHA256: hex.EncodeToString(sum[:]),
		SigSize: int64(len(sig)), UploadedBy: actorName(ctx)}
	if err := s.store.AddFirmware(ctx, f); err != nil {
		_ = os.Remove(binPath)
		_ = os.Remove(sigPath)
		if errors.Is(err, store.ErrConflict) {
			writeErr(w, http.StatusConflict, name+".bin is already stored")
			return
		}
		s.fail(w, err, "firmware")
		return
	}
	s.log.Info("firmware stored", "kind", f.Kind, "name", f.File, "version", version, "size", f.Size, "by", f.UploadedBy)
	writeJSON(w, http.StatusCreated, f)
}

func writeFileAtomic(p string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(p), ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func (s *Server) handleDeleteFirmware(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	ctx := r.Context()
	f, err := s.store.GetFirmware(ctx, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "firmware")
		return
	}
	if err := s.store.DeleteFirmware(ctx, f.ID); err != nil {
		s.fail(w, err, "firmware")
		return
	}
	_ = os.Remove(filepath.Join(s.firmwareDir(), f.Name+".bin"))
	_ = os.Remove(filepath.Join(s.firmwareDir(), f.Name+".bin.sig"))
	s.log.Info("firmware deleted", "name", f.File, "by", actorName(ctx))
	w.WriteHeader(http.StatusNoContent)
}

// handleFirmwareFile serves /fw/<name>.bin and /fw/<name>.bin.sig to devices:
// no login, no redirect, no compression, always a Content-Length.
func (s *Server) handleFirmwareFile(w http.ResponseWriter, r *http.Request) {
	file := chi.URLParam(r, "file")
	name, ctype := "", ""
	switch {
	case strings.HasSuffix(file, ".bin.sig"):
		name, ctype = strings.TrimSuffix(file, ".bin.sig"), "text/plain; charset=us-ascii"
	case strings.HasSuffix(file, ".bin"):
		name, ctype = strings.TrimSuffix(file, ".bin"), "application/octet-stream"
	}
	notFound := func() {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", "10")
		w.WriteHeader(http.StatusNotFound)
		if r.Method != http.MethodHead {
			_, _ = io.WriteString(w, "not found\n")
		}
	}
	if name == "" || !reFirmwareName.MatchString(name) {
		notFound()
		return
	}
	if _, err := s.store.FirmwareByName(r.Context(), name); err != nil {
		notFound()
		return
	}
	f, err := os.Open(filepath.Join(s.firmwareDir(), file))
	if err != nil {
		notFound()
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		notFound()
		return
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	h.Set("Cache-Control", "no-cache")
	h.Set("Last-Modified", st.ModTime().UTC().Format(http.TimeFormat))
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, f)
}

// ---- a device's update ----

// otaState is the "ota" object a device sends in every request.
type otaState struct {
	Slot    string `json:"slot"`
	State   string `json:"state"` // idle | busy | failed
	Pending bool   `json:"pending"`
	Key     *bool  `json:"key"`
	Percent *int   `json:"percent"`
	Msg     string `json:"msg"`
}

// otaOf reads the "ota" object and "fw" from a status; nil = the device sends none.
func otaOf(status json.RawMessage) (*otaState, string) {
	var st struct {
		FW  string    `json:"fw"`
		OTA *otaState `json:"ota"`
	}
	_ = json.Unmarshal(status, &st)
	return st.OTA, st.FW
}

// otaBlock says why a device cannot take an update now ("" = it can).
func (s *Server) otaBlock(ctx context.Context, d *store.Device, k *kinds.Kind) (string, int) {
	if !k.OTA {
		return "this kind of device does not update itself", http.StatusBadRequest
	}
	if d.LastSeenAt == "" {
		return "it has not checked in yet", http.StatusConflict
	}
	ota, _ := otaOf(d.Status)
	if ota == nil {
		return "its firmware cannot update itself yet (it reports no \"ota\"; 0.1.2 or later can)", http.StatusConflict
	}
	if ota.Key != nil && !*ota.Key {
		return "its firmware has no signing key built in, so it refuses every update", http.StatusConflict
	}
	if ota.State == "busy" {
		return "it is updating right now", http.StatusConflict
	}
	if s.store.OpenCommand(ctx, d.ID, "ota_update", time.Now().Add(-15*time.Minute).UTC().Format(time.RFC3339Nano)) {
		return "an update is already on its way (withdraw it on the Commands tab to send another)", http.StatusConflict
	}
	return "", 0
}

// firmwareURL is where a device fetches a release: the address it uses for its check-ins.
func (s *Server) firmwareURL(base, file string) string {
	if base == "" {
		base = strings.TrimRight(s.deviceURL(context.Background()), "/")
	}
	return base + "/fw/" + url.PathEscape(file)
}

func (s *Server) queueOTA(ctx context.Context, uid int64, d *store.Device, f *store.Firmware, force bool) (*store.Command, error) {
	args := map[string]any{"version": f.Version, "url": s.firmwareURL(d.LastBase, f.File)}
	if force {
		args["force"] = true
	}
	cmd, err := s.store.QueueCommand(ctx, uid, d.ID, "ota_update", args, actorName(ctx))
	if err == nil {
		s.demoNudge(d.ID)
	}
	return cmd, err
}

// handleDeviceFirmware queues ota_update for one device: {"firmware_id": n
// (0 = the newest), "force": bool, "confirm": true}.
func (s *Server) handleDeviceFirmware(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := actorID(ctx)
	if linkApp(ctx) != "" {
		writeErr(w, http.StatusForbidden, "only you can update a device's firmware, not a linked app")
		return
	}
	d, err := s.store.GetDevice(ctx, uid, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "device")
		return
	}
	k, ok := kinds.Get(d.Kind)
	if !ok {
		writeErr(w, http.StatusBadRequest, "unknown kind of device")
		return
	}
	var in struct {
		FirmwareID int64 `json:"firmware_id"`
		Force      bool  `json:"force"`
		Confirm    bool  `json:"confirm"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !in.Confirm {
		writeErr(w, http.StatusBadRequest, "please confirm: the device restarts into the new firmware")
		return
	}
	f, err := s.pickFirmware(ctx, k, in.FirmwareID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if why, code := s.otaBlock(ctx, d, k); why != "" {
		writeErr(w, code, d.Name+": "+why)
		return
	}
	cmd, err := s.queueOTA(ctx, uid, d, f, in.Force)
	if err != nil {
		s.fail(w, err, "command")
		return
	}
	writeJSON(w, http.StatusCreated, cmd)
}

func (s *Server) pickFirmware(ctx context.Context, k *kinds.Kind, id int64) (*store.Firmware, error) {
	fs, err := s.store.ListFirmware(ctx)
	if err != nil {
		return nil, err
	}
	for i := range fs {
		if fs[i].Kind == k.ID && (id == 0 || fs[i].ID == id) {
			return &fs[i], nil
		}
	}
	if id != 0 {
		return nil, errors.New("that firmware is not in the store (any more)")
	}
	return nil, errors.New("no firmware for " + k.Name + " in the store yet: upload one under Settings → Firmware")
}

// handleUpdateDevices queues a release for the person's devices of its kind:
// {"device_ids":[…], "force":bool, "confirm":true} or "dry_run":true to see
// what would happen. No device_ids = every one on an older version. One
// command each; none for a device that is updating, has an update on its way,
// cannot update itself, or (without force) already runs that version or newer.
func (s *Server) handleUpdateDevices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := actorID(ctx)
	if linkApp(ctx) != "" {
		writeErr(w, http.StatusForbidden, "only you can update firmware, not a linked app")
		return
	}
	var in struct {
		DeviceIDs []int64 `json:"device_ids"`
		Force     bool    `json:"force"`
		Confirm   bool    `json:"confirm"`
		DryRun    bool    `json:"dry_run"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	f, err := s.store.GetFirmware(ctx, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "firmware")
		return
	}
	if !in.Confirm && !in.DryRun {
		writeErr(w, http.StatusBadRequest, "please confirm: every device that gets it restarts")
		return
	}
	ds, err := s.store.ListDevices(ctx, uid)
	if err != nil {
		s.fail(w, err, "devices")
		return
	}
	picked := map[int64]bool{}
	for _, id := range in.DeviceIDs {
		picked[id] = true
	}
	mine := map[int64]bool{}
	for _, d := range ds {
		mine[d.ID] = true
	}
	for id := range picked {
		if !mine[id] {
			writeErr(w, http.StatusNotFound, "some of those devices are not yours or no longer exist")
			return
		}
	}
	type row struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		FW   string `json:"fw"`
		Why  string `json:"why,omitempty"`
	}
	out := struct {
		Queued  []row `json:"queued"`
		Skipped []row `json:"skipped"`
	}{[]row{}, []row{}}
	for i := range ds {
		d := &ds[i]
		if len(picked) > 0 && !picked[d.ID] {
			continue
		}
		k, ok := kinds.Get(d.Kind)
		if !ok || d.Demo {
			continue
		}
		_, fw := otaOf(d.Status)
		rw := row{ID: d.ID, Name: d.Name, FW: fw}
		c, known := compareVersions(fw, f.Version)
		switch {
		case d.Kind != f.Kind:
			rw.Why = "this firmware is for another kind of device"
		case !in.Force && known && c >= 0:
			rw.Why = "already on " + fw
		case !in.Force && !known && len(in.DeviceIDs) == 0:
			rw.Why = "its version is not known"
		}
		if rw.Why == "" {
			rw.Why, _ = s.otaBlock(ctx, d, k)
		}
		if rw.Why != "" {
			out.Skipped = append(out.Skipped, rw)
			continue
		}
		if !in.DryRun {
			if _, err := s.queueOTA(ctx, uid, d, f, in.Force); err != nil {
				s.fail(w, err, "command")
				return
			}
		}
		out.Queued = append(out.Queued, rw)
	}
	writeJSON(w, http.StatusOK, out)
}

// otaCommand turns a stored ota_update into what the device gets: the url on
// the address it called (base) and force when set; what went out is kept.
func (s *Server) otaCommand(ctx context.Context, id int64, args map[string]any, base string) map[string]any {
	stored, _ := args["url"].(string)
	file := path.Base(stored)
	if u, err := url.Parse(stored); err == nil {
		file = path.Base(u.Path)
	}
	out := map[string]any{"url": s.firmwareURL(base, file)}
	if f, _ := args["force"].(bool); f {
		out["force"] = true
	}
	kept := map[string]any{}
	for k, v := range args {
		kept[k] = v
	}
	kept["url"] = out["url"]
	_ = s.store.SetCommandArgs(ctx, id, kept)
	return out
}

// logOTA writes the firmware story into the device history: a new version
// running, an update that failed.
func (s *Server) logOTA(ctx context.Context, d *store.Device, status map[string]any) {
	b, _ := json.Marshal(status)
	now, fw := otaOf(b)
	before, oldFW := otaOf(d.Status)
	if fw != "" && oldFW != "" && fw != oldFW {
		slot := ""
		if now != nil && now.Slot != "" {
			slot = "running from " + now.Slot
		}
		_ = s.store.AddLog(ctx, d.UserID, d.ID, store.LogEntry{Actor: "device", Action: "firmware", Old: oldFW, New: fw, Detail: slot})
	}
	if now != nil && now.State == "failed" && (before == nil || before.State != "failed" || before.Msg != now.Msg) {
		_ = s.store.AddLog(ctx, d.UserID, d.ID, store.LogEntry{Actor: "device", Action: "firmware_failed", Detail: firstNonEmpty(now.Msg, "no reason given")})
	}
}
