package store

import (
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/abjelosevic88/pocket-homelab-devices/internal/kinds"
)

// 0004 moves devices.poll_s to the setting remote_poll_s: default intervals
// get no row, others become a new revision, a disagreeing row is overwritten.
func TestPollMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (name TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"0001_init.sql", "0002_readings_events.sql", "0003_device_weather.sql"} {
		b, _ := migrationFS.ReadFile("migrations/" + n)
		if _, err := db.Exec(string(b)); err != nil {
			t.Fatal(n, err)
		}
		_, _ = db.Exec(`INSERT INTO schema_migrations VALUES (?, 'x')`, n)
	}
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(q, err)
		}
	}
	must(`INSERT INTO users (id, email, name, password_hash, role) VALUES (1, 'a@b.c', 'A', '', 'admin')`)
	add := func(id int, kind string, poll, rev int) {
		must(`INSERT INTO devices (id, user_id, kind, name, hw_id, token_hash, poll_s, desired_rev, applied_rev) VALUES (?, 1, ?, 'x', ?, 'h', ?, ?, ?)`,
			id, kind, id, poll, rev, rev)
	}
	add(1, "ntp-clock", 30, 4)        // default: untouched
	add(2, "ntp-clock", 60, 4)        // → setting 60, rev 5
	add(3, "contact-sensor", 3600, 2) // its kind's default: untouched
	add(4, "ntp-clock", 30, 7)        // a fallback row 120 disagreed: → 30, rev 8
	must(`INSERT INTO device_settings (device_id, user_id, key, value, rev) VALUES (4, 1, 'remote_poll_s', '120', 3)`)
	db.Close()

	s, err := Open(path, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	clock, _ := kinds.Get("ntp-clock")
	door, _ := kinds.Get("contact-sensor")
	for _, c := range []struct {
		id   int64
		k    *kinds.Kind
		set  string
		rev  int64
		poll int
	}{{1, clock, "", 4, 30}, {2, clock, "60", 5, 60}, {3, door, "", 2, 3600}, {4, clock, "30", 8, 30}} {
		d, err := s.DeviceByID(t.Context(), c.id)
		if err != nil {
			t.Fatal(err)
		}
		if d.PollSet != c.set || d.DesiredRev != c.rev || d.PollS(c.k) != c.poll {
			t.Errorf("device %d: set %q rev %d poll %d, want %q %d %d", c.id, d.PollSet, d.DesiredRev, d.PollS(c.k), c.set, c.rev, c.poll)
		}
		if c.set != "" {
			ds, _ := s.Desired(t.Context(), 1, c.id)
			if ds["remote_poll_s"].Rev != c.rev {
				t.Errorf("device %d: setting rev %d", c.id, ds["remote_poll_s"].Rev)
			}
		}
	}
	var n int
	_ = s.DB.QueryRow(`SELECT COUNT(1) FROM pragma_table_info('devices') WHERE name = 'poll_s'`).Scan(&n)
	if n != 0 {
		t.Fatal("devices.poll_s is still there")
	}
}

// 0007: a device of the old simulated "button" kind becomes the Smart button
// (smart-button) and keeps only the settings the real button has.
func TestOneSmartButtonMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (name TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	entries, _ := migrationFS.ReadDir("migrations")
	for _, e := range entries {
		if e.Name() >= "0007" {
			break
		}
		b, _ := migrationFS.ReadFile("migrations/" + e.Name())
		if _, err := db.Exec(string(b)); err != nil {
			t.Fatal(e.Name(), err)
		}
		_, _ = db.Exec(`INSERT INTO schema_migrations VALUES (?, 'x')`, e.Name())
	}
	for _, q := range []string{
		`INSERT INTO users (id, email, name, password_hash, role) VALUES (1, 'a@b.c', 'A', '', 'admin')`,
		`INSERT INTO devices (id, user_id, kind, name, hw_id, token_hash) VALUES (1, 1, 'button', 'Desk', 'A1', 'h'), (2, 1, 'ntp-clock', 'Clock', 'A2', 'h')`,
		`INSERT INTO device_settings (device_id, user_id, key, value) VALUES (1, 1, 'single_name', 'Lamp'), (1, 1, 'wifi_tx', '12'), (2, 1, 'brightness', '40')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	db.Close()
	s, err := Open(path, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	d, _ := s.DeviceByID(t.Context(), 1)
	if d.Kind != "smart-button" {
		t.Fatalf("kind %q", d.Kind)
	}
	if ds, _ := s.Desired(t.Context(), 1, 1); len(ds) != 1 || ds["wifi_tx"].Value != "12" {
		t.Fatalf("button settings: %v", ds)
	}
	if ds, _ := s.Desired(t.Context(), 1, 2); ds["brightness"].Value != "40" {
		t.Fatalf("the clock lost a setting: %v", ds)
	}
}

// 0009: no desired ssid / pass survives (they go once, as a WiFi change).
func TestWiFiSettingsDropped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "d.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`CREATE TABLE schema_migrations (name TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`)
	entries, _ := migrationFS.ReadDir("migrations")
	for _, e := range entries {
		if e.Name() >= "0009" {
			break
		}
		b, _ := migrationFS.ReadFile("migrations/" + e.Name())
		if _, err := db.Exec(string(b)); err != nil {
			t.Fatal(e.Name(), err)
		}
		_, _ = db.Exec(`INSERT INTO schema_migrations VALUES (?, 'x')`, e.Name())
	}
	for _, q := range []string{
		`INSERT INTO users (id, email, name, password_hash, role) VALUES (1, 'a@b.c', 'A', '', 'admin')`,
		`INSERT INTO devices (id, user_id, kind, name, hw_id, token_hash) VALUES (1, 1, 'ntp-clock', 'Clock', 'A1', 'h')`,
		`INSERT INTO device_settings (device_id, user_id, key, value) VALUES (1, 1, 'ssid', 'Old'), (1, 1, 'pass', 'plain-old-pass'), (1, 1, 'alarm', 'on')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	db.Close()
	s, err := Open(path, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if ds, _ := s.Desired(t.Context(), 1, 1); len(ds) != 1 || ds["alarm"].Value != "on" {
		t.Fatalf("left: %v", ds)
	}
}
