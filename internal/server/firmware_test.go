package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

// fakeApp makes an ESP-IDF app image: 0xE9, app description at 32.
func fakeApp(version string, size int) []byte {
	b := make([]byte, size)
	b[0] = 0xE9
	copy(b[32:], []byte{0x32, 0x54, 0xCD, 0xAB})
	copy(b[48:80], version)
	copy(b[80:112], "apx-ntp-clock")
	for i := 112; i < size; i++ {
		b[i] = byte(i * 7)
	}
	return b
}

func fakeSig() []byte {
	return []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x30}, 70)) + "\n") // 96 characters
}

func (a *app) upload(auth string, files map[string][]byte) (int, map[string]any) {
	a.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for name, b := range files {
		fw, _ := mw.CreateFormFile("files", name)
		_, _ = fw.Write(b)
	}
	_ = mw.WriteField("kind", "ntp-clock")
	_ = mw.Close()
	req, _ := http.NewRequest("POST", a.url+"/api/v1/firmware", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+auth)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer res.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(res.Body).Decode(&m)
	return res.StatusCode, m
}

func (a *app) syncHost(token string, body []byte, host, proto string) map[string]any {
	a.t.Helper()
	req, _ := http.NewRequest("POST", a.url+"/api/v1/device/sync", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Host = host
	if proto != "" {
		req.Header.Set("X-Forwarded-Proto", proto)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer res.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(res.Body).Decode(&m)
	return m
}

func TestFirmwareStoreAndFiles(t *testing.T) {
	a := newApp(t, nil)
	bin, sig := fakeApp("0.1.2", 300000), fakeSig()
	n := "apx-ntp-clock-0.1.2"

	for _, c := range []struct {
		files map[string][]byte
		want  string
	}{
		{map[string][]byte{n + ".bin": bin}, ".sig is missing"},
		{map[string][]byte{n + ".bin.sig": sig}, ".bin is missing"},
		{map[string][]byte{n + ".bin": bin, "other.bin.sig": sig}, "names do not match"},
		{map[string][]byte{n + ".bin": append([]byte{0x00}, bin[1:]...), n + ".bin.sig": sig}, "0xE9"},
		{map[string][]byte{n + ".bin": fakeApp("0.1.2", 1992295), n + ".bin.sig": sig}, "1.9 MiB"},
		{map[string][]byte{n + ".bin": bin, n + ".bin.sig": []byte("abc\n")}, "90 to 100"},
		{map[string][]byte{n + ".bin": bin, n + ".bin.sig": []byte(strings.Repeat("A", 48) + "\n" + strings.Repeat("A", 48))}, "one line"},
		{map[string][]byte{n + ".bin": bin, n + ".bin.sig": []byte(strings.Repeat("*", 96))}, "base64"},
	} {
		code, m := a.upload(a.alice, c.files)
		if code != 400 || !strings.Contains(fmt.Sprint(m["error"]), c.want) {
			t.Errorf("%v: %d %v, want %q", keys(c.files), code, m, c.want)
		}
	}
	if code, _ := a.upload(a.bob, map[string][]byte{n + ".bin": bin, n + ".bin.sig": sig}); code != 403 {
		t.Fatalf("a member uploaded firmware: %d", code)
	}
	code, m := a.upload(a.alice, map[string][]byte{n + ".bin": bin, n + ".bin.sig": sig})
	if code != 201 || m["version"] != "0.1.2" || m["project"] != "apx-ntp-clock" || num(m, "size") != 300000 || len(fmt.Sprint(m["sha256"])) != 64 || m["file"] != n+".bin" {
		t.Fatalf("upload: %d %v", code, m)
	}
	if code, _ := a.upload(a.alice, map[string][]byte{n + ".bin": bin, n + ".bin.sig": sig}); code != 409 {
		t.Fatalf("the same name twice: %d", code)
	}

	// public files: no login, a length, no compression, the exact bytes
	for _, c := range []struct {
		file, ctype string
		body        []byte
	}{{n + ".bin", "application/octet-stream", bin}, {n + ".bin.sig", "text/plain; charset=us-ascii", sig}} {
		for _, method := range []string{"HEAD", "GET"} {
			req, _ := http.NewRequest(method, a.url+"/fw/"+c.file, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			res, err := http.DefaultTransport.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != 200 || res.Header.Get("Content-Length") != fmt.Sprint(len(c.body)) || res.Header.Get("Content-Type") != c.ctype ||
				res.Header.Get("Content-Encoding") != "" || len(res.TransferEncoding) != 0 {
				t.Fatalf("%s %s: %d %v %v", method, c.file, res.StatusCode, res.Header, res.TransferEncoding)
			}
			if method == "GET" && !bytes.Equal(got, c.body) {
				t.Fatalf("GET %s: the bytes changed", c.file)
			}
		}
	}
	for _, p := range []string{"/fw/nothing.bin", "/fw/" + n + ".exe", "/fw/..%2Fpocket-devices.db"} {
		res, _ := http.Get(a.url + p)
		res.Body.Close()
		if res.StatusCode != 404 {
			t.Fatalf("%s: %d", p, res.StatusCode)
		}
	}

	list := a.expectList(a.bob, "/api/v1/firmware")
	if len(list) != 1 {
		t.Fatalf("list: %v", list)
	}
	id := num(list[0].(map[string]any), "id")
	a.expect(403, a.bob, "DELETE", fmt.Sprintf("/api/v1/firmware/%d", int(id)), nil)
	a.expect(204, a.alice, "DELETE", fmt.Sprintf("/api/v1/firmware/%d", int(id)), nil)
	res, _ := http.Get(a.url + "/fw/" + n + ".bin")
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatalf("deleted firmware still served: %d", res.StatusCode)
	}
}

func keys(m map[string][]byte) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	return out
}

func (a *app) expectList(auth, path string) []any {
	a.t.Helper()
	code, _, l := a.call(auth, "GET", path, nil)
	if code != 200 {
		a.t.Fatalf("GET %s: %d", path, code)
	}
	return l
}

func TestOTAUpdate(t *testing.T) {
	a := newApp(t, nil)
	n := "apx-ntp-clock-0.1.2"
	if code, m := a.upload(a.alice, map[string][]byte{n + ".bin": fakeApp("0.1.2", 4096), n + ".bin.sig": fakeSig()}); code != 201 {
		t.Fatalf("upload: %d %v", code, m)
	}
	id, _, c, cl := a.addClock(a.alice, "9C139E4E3C60")
	path := fmt.Sprintf("/api/v1/devices/%d", id)

	// before the first check-in nothing is known
	a.expect(409, a.alice, "POST", path+"/firmware", map[string]any{"confirm": true})
	a.sync(cl, c)
	a.expect(400, a.alice, "POST", path+"/firmware", map[string]any{})
	a.expect(400, a.alice, "POST", path+"/commands", map[string]any{"name": "ota_update", "confirm": true})
	cmd := a.expect(201, a.alice, "POST", path+"/firmware", map[string]any{"confirm": true, "force": true})
	if cmd["name"] != "ota_update" {
		t.Fatalf("queued: %v", cmd)
	}
	a.expect(409, a.alice, "POST", path+"/firmware", map[string]any{"confirm": true}) // never twice

	// the address is the one the clock called
	body, _ := json.Marshal(map[string]any{"device_id": "9C139E4E3C60", "fw": "0.1.1", "config_rev": c.Rev(),
		"ota": map[string]any{"slot": "ota_0", "state": "idle", "pending": false, "key": true}})
	ans := a.syncHost(cl.Token, body, "hs.local", "")
	cmds, _ := ans["commands"].([]any)
	if len(cmds) != 1 {
		t.Fatalf("answer: %v", ans)
	}
	got := cmds[0].(map[string]any)
	if got["name"] != "ota_update" || got["url"] != "http://hs.local/fw/"+n+".bin" || got["force"] != true || !strings.HasPrefix(fmt.Sprint(got["id"]), "c-") || len(got) != 4 {
		t.Fatalf("command: %v", got)
	}
	if ans2 := a.syncHost(cl.Token, body, "hs.local", ""); ans2["commands"] != nil {
		t.Fatalf("delivered twice: %v", ans2)
	}
	hist := a.expectList(a.alice, path+"/commands")
	if args := hist[0].(map[string]any)["args"].(map[string]any); args["url"] != "http://hs.local/fw/"+n+".bin" || args["version"] != "0.1.2" {
		t.Fatalf("kept args: %v", args)
	}

	// a failure is shown and written down once
	fail, _ := json.Marshal(map[string]any{"device_id": "9C139E4E3C60", "fw": "0.1.1", "config_rev": c.Rev(),
		"command_results": []any{map[string]any{"id": got["id"], "ok": true, "msg": "downloading"}},
		"ota":             map[string]any{"slot": "ota_0", "state": "failed", "pending": false, "key": true, "msg": "signature wrong"}})
	a.syncHost(cl.Token, fail, "hs.local", "")
	a.syncHost(cl.Token, fail, "hs.local", "")
	d := a.ok(a.alice, "GET", path, nil)
	st := d["device"].(map[string]any)["status"].(map[string]any)
	if ota := st["ota"].(map[string]any); ota["state"] != "failed" || ota["msg"] != "signature wrong" || st["fw"] != "0.1.1" {
		t.Fatalf("status: %v", st)
	}
	log := a.expectList(a.alice, path+"/log")
	fails := 0
	for _, e := range log {
		if e.(map[string]any)["action"] == "firmware_failed" {
			fails++
		}
	}
	if fails != 1 {
		t.Fatalf("firmware_failed logged %d times: %v", fails, log)
	}
	hist = a.expectList(a.alice, path+"/commands")
	if h := hist[0].(map[string]any); h["state"] != "done" || h["result"] != "downloading" {
		t.Fatalf("result: %v", h)
	}

	// https behind a proxy
	a.expect(201, a.alice, "POST", path+"/firmware", map[string]any{"confirm": true})
	ans = a.syncHost(cl.Token, body, "devices.example.org", "https")
	if u := ans["commands"].([]any)[0].(map[string]any)["url"]; u != "https://devices.example.org/fw/"+n+".bin" {
		t.Fatalf("url behind a proxy: %v", u)
	}
}

func TestOTAUpdateAll(t *testing.T) {
	a := newApp(t, nil)
	n := "apx-ntp-clock-0.1.2"
	_, m := a.upload(a.alice, map[string][]byte{n + ".bin": fakeApp("0.1.2", 4096), n + ".bin.sig": fakeSig()})
	fid := int(num(m, "id"))
	_, _, c1, cl1 := a.addClock(a.alice, "A1B2C3D4E5F1")
	_, _, c2, cl2 := a.addClock(a.alice, "A1B2C3D4E5F2")
	_, _, c3, cl3 := a.addClock(a.alice, "A1B2C3D4E5F3")
	c2.FW = "0.1.2"
	c3.FailOTA("")
	c3.OTA.State = "busy"
	a.sync(cl1, c1)
	a.sync(cl2, c2)
	a.sync(cl3, c3)
	path := fmt.Sprintf("/api/v1/firmware/%d/update-all", fid)
	a.expect(400, a.alice, "POST", path, map[string]any{})
	out := a.ok(a.alice, "POST", path, map[string]any{"confirm": true})
	q, s := out["queued"].([]any), out["skipped"].([]any)
	if len(q) != 1 || q[0].(map[string]any)["fw"] != "0.1.0" || len(s) != 2 {
		t.Fatalf("update all: %v", out)
	}
	// again: the first one has it on its way
	out = a.ok(a.alice, "POST", path, map[string]any{"confirm": true})
	if len(out["queued"].([]any)) != 0 {
		t.Fatalf("queued twice: %v", out)
	}

	// the simulated clock takes it: busy, then 0.1.2 from the other slot, pending until confirmed
	for i := 0; i < 4; i++ {
		a.sync(cl1, c1)
	}
	if c1.FW != "0.1.2" || c1.OTA.Slot != "ota_1" {
		t.Fatalf("sim after the update: %s %+v", c1.FW, c1.OTA)
	}
}

func TestOTAUpdateChosenDevices(t *testing.T) {
	a := newApp(t, nil)
	n := "apx-ntp-clock-0.1.2"
	_, m := a.upload(a.alice, map[string][]byte{n + ".bin": fakeApp("0.1.2", 4096), n + ".bin.sig": fakeSig()})
	fid := int(num(m, "id"))
	if l := a.expectList(a.alice, "/api/v1/firmware?kind=ntp-clock"); len(l) != 1 {
		t.Fatalf("list of the kind: %v", l)
	}
	if l := a.expectList(a.alice, "/api/v1/firmware?kind=smart-plug"); len(l) != 0 {
		t.Fatalf("a plug sees clock firmware: %v", l)
	}
	id1, _, c1, cl1 := a.addClock(a.alice, "B1B2C3D4E5F1")
	id2, _, c2, cl2 := a.addClock(a.alice, "B1B2C3D4E5F2")
	id3, _, c3, cl3 := a.addClock(a.alice, "B1B2C3D4E5F3")
	c3.FW = "0.1.2"
	a.sync(cl1, c1)
	a.sync(cl2, c2)
	a.sync(cl3, c3)
	path := fmt.Sprintf("/api/v1/firmware/%d/update", fid)

	// only the chosen one
	out := a.ok(a.alice, "POST", path, map[string]any{"confirm": true, "device_ids": []int64{id2}})
	if q := out["queued"].([]any); len(q) != 1 || num(q[0].(map[string]any), "id") != float64(id2) {
		t.Fatalf("chosen: %v", out)
	}
	// the same version only with force
	out = a.ok(a.alice, "POST", path, map[string]any{"dry_run": true, "device_ids": []int64{id3}})
	if len(out["queued"].([]any)) != 0 {
		t.Fatalf("same version without force: %v", out)
	}
	out = a.ok(a.alice, "POST", path, map[string]any{"confirm": true, "force": true, "device_ids": []int64{id1, id3}})
	if len(out["queued"].([]any)) != 2 {
		t.Fatalf("forced: %v", out)
	}
	// someone else's device
	bobClock, _, _, _ := a.addClock(a.bob, "B1B2C3D4E5F9")
	a.expect(404, a.alice, "POST", path, map[string]any{"confirm": true, "device_ids": []int64{bobClock}})
	// a kind that does not update itself
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("kind", "smart-plug")
	_ = mw.Close()
	req, _ := http.NewRequest("POST", a.url+"/api/v1/firmware", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+a.alice)
	res, _ := http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatalf("firmware for a plug: %d", res.StatusCode)
	}
}
