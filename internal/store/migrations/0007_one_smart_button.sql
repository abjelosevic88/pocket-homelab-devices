-- One Smart button: the simulated kind "button" is gone; the real button
-- (kind generic-button, shown as "Smart button") takes its devices. Settings
-- set here that the real button does not have are dropped; the device takes
-- the rest with its next press. Its old events stay in its history.
UPDATE devices SET kind = 'generic-button', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE kind = 'button';
DELETE FROM device_settings
  WHERE device_id IN (SELECT id FROM devices WHERE kind = 'generic-button')
    AND key NOT IN ('ssid', 'pass', 'hostname', 'wifi_tx', 'connect_to_s', 'reply_to_s', 'result_ms', 'long_press_ms',
                    'bat_low_mv', 'bat_off_mv', 'log', 'remote', 'server_url', 'device_token');
