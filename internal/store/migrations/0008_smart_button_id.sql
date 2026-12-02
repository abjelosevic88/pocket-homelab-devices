-- The Smart button's kind id is now smart-button, the device_type its
-- firmware sends now (its first firmware sent generic-button, still
-- accepted as an alias). Devices and stored firmware move over.
UPDATE devices SET kind = 'smart-button', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE kind IN ('generic-button', 'button');
UPDATE firmware SET kind = 'smart-button' WHERE kind = 'generic-button';
DELETE FROM cache WHERE key LIKE 'wrongtype:%';
