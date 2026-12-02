-- The outdoor temperature the server fetches for a device (kinds with
-- server_weather, the NTP Clock): the last good value and the last error, so
-- the answer keeps the last good value and the device page can say why it is
-- empty.
CREATE TABLE device_weather (
  device_id  INTEGER PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
  temp_c     REAL,                       -- last good value, °C
  fetched_at TEXT NOT NULL DEFAULT '',   -- when temp_c was fetched, UTC
  source     TEXT NOT NULL DEFAULT '',   -- "Pocket Weather" | "Open-Meteo"
  place      TEXT NOT NULL DEFAULT '',
  lat        REAL,                       -- the spot temp_c is for
  lon        REAL,
  error      TEXT NOT NULL DEFAULT '',   -- last failure ('' after a success)
  error_at   TEXT NOT NULL DEFAULT '',
  tried_at   TEXT NOT NULL DEFAULT ''    -- last attempt, good or bad
);
