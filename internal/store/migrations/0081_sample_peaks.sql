-- SPDX-License-Identifier: AGPL-3.0-or-later
-- ADR-0052 addendum 1: the 5 min and 1 h points also keep the highest 15 s
-- value of their step, so a short spike stays visible in the 24 h, 7 d and
-- 30 d charts. NULL in rows written before: the average stands in.
ALTER TABLE host_samples ADD COLUMN cpu_busy_max REAL;
ALTER TABLE host_samples ADD COLUMN cpu_iowait_max REAL;
ALTER TABLE host_samples ADD COLUMN load1_max REAL;
ALTER TABLE host_samples ADD COLUMN mem_used_max INTEGER;
ALTER TABLE site_samples ADD COLUMN cpu_max REAL;
ALTER TABLE site_samples ADD COLUMN mem_max INTEGER;
ALTER TABLE site_samples ADD COLUMN io_read_max REAL;
ALTER TABLE site_samples ADD COLUMN io_write_max REAL;
ALTER TABLE site_samples ADD COLUMN http_in_max REAL;
ALTER TABLE site_samples ADD COLUMN http_out_max REAL;
