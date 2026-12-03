-- SPDX-License-Identifier: AGPL-3.0-or-later
-- When an account last logged in (ADR-0035): set with every new session,
-- by password, passkey or an accepted invitation. NULL means never.
ALTER TABLE users ADD COLUMN last_login_at INTEGER CHECK (last_login_at IS NULL OR last_login_at > 0);

-- Existing accounts take their last login from the audit log, as far as it
-- still reaches back.
UPDATE users SET last_login_at = (
    SELECT CAST(strftime('%s', max(a.at)) AS INTEGER) FROM audit_log AS a
    WHERE a.user_id = users.id AND a.action IN ('login', 'invitation.accept'));
