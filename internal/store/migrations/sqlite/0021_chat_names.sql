-- The name of the Telegram chat that a channel writes to, beside its number in target: it is only shown.
ALTER TABLE alert_channels ADD COLUMN target_name TEXT NOT NULL DEFAULT '';
