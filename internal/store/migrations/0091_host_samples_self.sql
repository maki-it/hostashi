-- SPDX-License-Identifier: AGPL-3.0-or-later
-- ADR-0052 addendum 4: the 5 min and 1 h points also keep how much CPU and
-- memory Hostashi's own units used (panel, agent, database tool, background
-- jobs), as JSON in the shape of the API. NULL in rows written before.
ALTER TABLE host_samples ADD COLUMN self TEXT;
