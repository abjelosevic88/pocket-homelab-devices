-- The check-in interval is now the device setting remote_poll_s (the clock
-- keeps it in flash and, from firmware 0.1.0, ignores poll_s in the answer).
-- devices.poll_s goes away so there is one source only.
--
-- Carried over as a setting set here (a new revision, delivered at the next
-- check-in): an interval other than the kind's default, or one that differs
-- from a remote_poll_s already set here (until now poll_s won). Devices on
-- their default (30 s for the clock) get no row: they keep the default.
-- Kind defaults: button, door, leak, motion 3600 s; climate 300 s; others 30 s.
CREATE TEMP TABLE poll_move AS
  SELECT d.id FROM devices d
  LEFT JOIN device_settings s ON s.device_id = d.id AND s.key = 'remote_poll_s'
  WHERE d.poll_s BETWEEN 10 AND 86400
    AND ((s.key IS NULL AND d.poll_s <> CASE
            WHEN d.kind IN ('button', 'contact-sensor', 'leak-sensor', 'motion-sensor') THEN 3600
            WHEN d.kind = 'climate-sensor' THEN 300
            ELSE 30 END)
      OR (s.key IS NOT NULL AND s.value <> CAST(d.poll_s AS TEXT)));

UPDATE devices SET desired_rev = desired_rev + 1, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
  WHERE id IN (SELECT id FROM poll_move);

INSERT INTO device_settings (device_id, user_id, key, value, rev, updated_at)
  SELECT id, user_id, 'remote_poll_s', CAST(poll_s AS TEXT), desired_rev, strftime('%Y-%m-%dT%H:%M:%fZ','now')
  FROM devices WHERE id IN (SELECT id FROM poll_move)
  ON CONFLICT(device_id, key) DO UPDATE SET value = excluded.value, rev = excluded.rev, updated_at = excluded.updated_at;

INSERT INTO device_log (user_id, device_id, actor, action, key, new_value, detail)
  SELECT user_id, id, 'upgrade', 'setting', 'remote_poll_s', CAST(poll_s AS TEXT), 'check-in interval moved to the device setting'
  FROM devices WHERE id IN (SELECT id FROM poll_move);

DROP TABLE poll_move;

ALTER TABLE devices DROP COLUMN poll_s;
