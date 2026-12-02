-- Firmware releases for devices that update themselves (the NTP Clock from
-- 0.1.2): <name>.bin + <name>.bin.sig kept byte for byte under
-- DATA_DIR/firmware and served without login at /fw/<name>.bin(.sig). The
-- device checks the signature itself; the server signs and verifies nothing.
CREATE TABLE firmware (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  kind        TEXT NOT NULL DEFAULT 'ntp-clock',
  name        TEXT NOT NULL UNIQUE,          -- file name without .bin
  version     TEXT NOT NULL,                 -- esp_app_desc_t.version
  project     TEXT NOT NULL DEFAULT '',      -- esp_app_desc_t.project_name
  size        INTEGER NOT NULL,              -- bytes of the .bin
  sha256      TEXT NOT NULL,                 -- hex of the .bin
  sig_size    INTEGER NOT NULL,
  uploaded_by TEXT NOT NULL DEFAULT '',
  uploaded_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

-- scheme://host the device used for its last check-in (where it fetches /fw/ from)
ALTER TABLE devices ADD COLUMN last_base TEXT NOT NULL DEFAULT '';
