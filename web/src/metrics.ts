// SPDX-License-Identifier: AGPL-3.0-or-later

// The switch of the Prometheus endpoint /metrics (ADR-0022). Only a browser
// session of an admin may read or change it; scraping needs an API token.
import { request } from "./api";

export type MetricsSetting = { enabled: boolean };

export const getMetricsSetting = () => request<MetricsSetting>("GET", "/settings/metrics");
export const setMetricsSetting = (enabled: boolean) => request<MetricsSetting>("PUT", "/settings/metrics", { enabled });

// The public documentation of the endpoint.
export const metricsDocsUrl = "https://hostashi.com/docs/Metrics/";

// metricsUrl is where a scraper reads the panel it was opened at.
export const metricsUrl = (origin: string) => origin.replace(/\/+$/, "") + "/metrics";
