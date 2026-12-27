-- SPDX-License-Identifier: AGPL-3.0-or-later
-- A scan also compares WordPress and its plugins with what WordPress.org
-- published (ADR-0103). scan_runs.compare says what a run compared and
-- what it could not, as JSON; '' for a run that did not look at WordPress.
-- scan_findings.original_sha256 is the published content that took the
-- place of a changed file; that file is then in the quarantine.

ALTER TABLE scan_runs ADD COLUMN compare TEXT NOT NULL DEFAULT ''
    CHECK (compare = '' OR (json_valid(compare) AND json_type(compare) = 'object' AND length(compare) <= 500000));

ALTER TABLE scan_findings ADD COLUMN original_sha256 TEXT NOT NULL DEFAULT ''
    CHECK (original_sha256 = '' OR (state = 'quarantined' AND length(original_sha256) = 64 AND original_sha256 NOT GLOB '*[^0-9a-f]*'));
