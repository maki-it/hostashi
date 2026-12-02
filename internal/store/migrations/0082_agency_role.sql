-- SPDX-License-Identifier: AGPL-3.0-or-later
-- The role agency (ADR-0088): grants like the role user, and a maximum
-- number of sites the account may create itself.

-- The grant triggers name users.role, and SQLite refuses to drop a column
-- that a trigger uses, so they go first and come back below.
DROP TRIGGER site_grants_only_users;
DROP TRIGGER users_role_drops_grants;

-- A changed CHECK needs a new column, as in 0021: rebuilding users would
-- cascade-delete sessions, tokens and passkeys.
ALTER TABLE users ADD COLUMN role_new TEXT NOT NULL DEFAULT 'user'
    CHECK (role_new IN ('admin', 'manager', 'agency', 'user'));
UPDATE users SET role_new = role;
ALTER TABLE users DROP COLUMN role;
ALTER TABLE users RENAME COLUMN role_new TO role;

-- How many sites an agency may hold before it can create no more; 0 means
-- it creates none. Only read for the role agency.
ALTER TABLE users ADD COLUMN max_sites INTEGER NOT NULL DEFAULT 0
    CHECK (max_sites BETWEEN 0 AND 1000);

CREATE TRIGGER site_grants_only_grantees
BEFORE INSERT ON site_grants
WHEN (SELECT role FROM users WHERE id = NEW.user_id) NOT IN ('user', 'agency')
BEGIN
    SELECT RAISE(ABORT, 'site grants are only for the roles user and agency');
END;

-- Moving to a role that reaches every site ends every grant; a change
-- between user and agency keeps them.
CREATE TRIGGER users_role_drops_grants
AFTER UPDATE OF role ON users
WHEN NEW.role NOT IN ('user', 'agency')
BEGIN
    DELETE FROM site_grants WHERE user_id = NEW.id;
END;
