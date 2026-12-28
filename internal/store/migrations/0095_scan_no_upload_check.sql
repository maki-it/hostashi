-- SPDX-License-Identifier: AGPL-3.0-or-later
-- The scan of 1.38.0 also flagged PHP code in the upload folder of
-- WordPress. That check is gone (ADR-0103, addendum 1), and so are its
-- findings, except for files in the quarantine: they can still be put back.

DELETE FROM scan_findings WHERE signature = 'Hostashi.WordPress.UploadPHP' AND state <> 'quarantined';
