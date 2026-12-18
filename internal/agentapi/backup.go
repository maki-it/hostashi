// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// ErrBackupInvalid wraps every backup settings error.
var ErrBackupInvalid = errors.New("backup: invalid settings")

var (
	// An SFTP login name: letters, digits, dot, underscore and dash, as
	// Linux, NAS and hosting accounts use them (u123456-sub1, backup_web3,
	// first.last). Never a leading dash, never @, : or /.
	sftpUserRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,63}$`)
	hostnameRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	// A path relative to the login directory, or absolute with a leading
	// slash: segments of plain characters.
	remotePathRe = regexp.MustCompile(`^/?[A-Za-z0-9_-][A-Za-z0-9._-]{0,63}(/[A-Za-z0-9_-][A-Za-z0-9._-]{0,63}){0,7}$`)
)

// Backup target kinds (ADR-0081). A target without a kind is SFTP, as
// every target was before S3 existed.
const (
	BackupKindSFTP = "sftp"
	BackupKindS3   = "s3"
)

// BackupTarget is where the repository lives: an SFTP account (any SSH
// server with SFTP and key login, for example a Hetzner Storage Box, a NAS
// or another Linux server; ADR-0008, recommendation 2) or a bucket of an
// S3-compatible object storage (ADR-0081). It is never a free-form restic
// URL.
type BackupTarget struct {
	// Kind is BackupKindSFTP (or empty) or BackupKindS3.
	Kind string `json:"kind,omitempty"`
	// SFTP only; empty for S3.
	User string `json:"user"`
	Host string `json:"host"` // lowercase DNS name or IP address
	Port int    `json:"port"`
	Path string `json:"path"` // relative to the login directory, or absolute
	// S3 only; nil for SFTP.
	S3 *BackupS3 `json:"s3,omitempty"`
}

// Bucket lookup styles of restic's S3 backend.
const (
	BackupS3LookupAuto = "auto"
	BackupS3LookupDNS  = "dns"
	BackupS3LookupPath = "path"
)

// Bounds of the S3 fields.
const (
	MaxBackupS3Secret = 256
	MaxBackupS3CA     = 64 << 10
)

// BackupS3 is a bucket of an S3-compatible object storage (ADR-0081).
// The connection is always HTTPS.
type BackupS3 struct {
	// Endpoint is the host of the S3 API, a lowercase DNS name or an IP
	// address, with an optional ":port" (IPv6 in brackets).
	Endpoint string `json:"endpoint"`
	Bucket   string `json:"bucket"`
	// Prefix is an optional directory inside the bucket.
	Prefix string `json:"prefix,omitempty"`
	// Region is optional; restic's default is used when empty.
	Region string `json:"region,omitempty"`
	// BucketLookup is auto (also when empty), dns or path.
	BucketLookup string `json:"bucketLookup,omitempty"`
	AccessKeyID  string `json:"accessKeyId"`
	// SecretAccessKey is write-only: the agent stores it apart from the
	// settings and never returns it. Empty keeps the stored one.
	SecretAccessKey string `json:"secretAccessKey,omitempty"`
	// CACert is an optional PEM CA for a self-hosted S3 server; system
	// CAs are used when empty. TLS is always verified.
	CACert string `json:"caCert,omitempty"`
}

var (
	s3BucketRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	s3PrefixRe = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]{0,63}(/[A-Za-z0-9_-][A-Za-z0-9._-]{0,63}){0,7}$`)
	s3RegionRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	// Access key IDs of AWS, Hetzner, Backblaze, R2, Wasabi and Garage are
	// letters and digits; a few use dots, dashes or underscores.
	s3KeyIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// SplitBackupEndpoint splits an S3 endpoint into host and port (0 when
// none is given) and checks both.
func SplitBackupEndpoint(e string) (string, int, error) {
	host, port := e, 0

	switch {
	case strings.HasPrefix(e, "[") && strings.HasSuffix(e, "]"):
		// An IPv6 address without a port.
		host = e[1 : len(e)-1]
		if !strings.Contains(host, ":") {
			return "", 0, fmt.Errorf("%w: endpoint", ErrBackupInvalid)
		}
	case strings.Count(e, ":") > 1 && !strings.HasPrefix(e, "["):
		// An IPv6 address must be in brackets, as in the URL.
		return "", 0, fmt.Errorf("%w: an IPv6 endpoint must be written in brackets", ErrBackupInvalid)
	case strings.Contains(e, ":"):
		h, p, err := net.SplitHostPort(e)
		if err != nil {
			return "", 0, fmt.Errorf("%w: endpoint", ErrBackupInvalid)
		}

		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p {
			return "", 0, fmt.Errorf("%w: endpoint port", ErrBackupInvalid)
		}

		if strings.HasPrefix(e, "[") && !strings.Contains(h, ":") {
			return "", 0, fmt.Errorf("%w: only an IPv6 endpoint is written in brackets", ErrBackupInvalid)
		}

		host, port = h, n
	}

	if !backupHost(host) {
		return "", 0, fmt.Errorf("%w: endpoint must be a lowercase DNS name or an IP address, with an optional port", ErrBackupInvalid)
	}

	return host, port, nil
}

// ValidBackupS3Secret accepts printable ASCII without spaces.
func ValidBackupS3Secret(s string) bool {
	if s == "" || len(s) > MaxBackupS3Secret {
		return false
	}

	for i := range len(s) {
		if s[i] <= 0x20 || s[i] > 0x7e {
			return false
		}
	}

	return true
}

// Validate checks every field on its own. The secret may be empty here;
// the agent requires one when it has none stored.
func (s BackupS3) Validate() error {
	if _, _, err := SplitBackupEndpoint(s.Endpoint); err != nil {
		return err
	}

	switch {
	case !s3BucketRe.MatchString(s.Bucket) || strings.Contains(s.Bucket, ".."):
		return fmt.Errorf("%w: bucket must be 3 to 63 lowercase letters, digits, dots and dashes", ErrBackupInvalid)
	case s.Prefix != "" && (!s3PrefixRe.MatchString(s.Prefix) || strings.Contains(s.Prefix, "..")):
		return fmt.Errorf("%w: prefix must be a relative path without dot-dot segments", ErrBackupInvalid)
	case s.Region != "" && !s3RegionRe.MatchString(s.Region):
		return fmt.Errorf("%w: region", ErrBackupInvalid)
	case s.BucketLookup != "" && s.BucketLookup != BackupS3LookupAuto && s.BucketLookup != BackupS3LookupDNS && s.BucketLookup != BackupS3LookupPath:
		return fmt.Errorf("%w: bucket lookup must be auto, dns or path", ErrBackupInvalid)
	case !s3KeyIDRe.MatchString(s.AccessKeyID):
		return fmt.Errorf("%w: access key ID", ErrBackupInvalid)
	case s.SecretAccessKey != "" && !ValidBackupS3Secret(s.SecretAccessKey):
		return fmt.Errorf("%w: secret access key must be 1 to %d printable characters without spaces", ErrBackupInvalid, MaxBackupS3Secret)
	}

	if s.CACert != "" {
		if len(s.CACert) > MaxBackupS3CA || !x509.NewCertPool().AppendCertsFromPEM([]byte(s.CACert)) {
			return fmt.Errorf("%w: the CA certificate must be PEM of at most %d bytes", ErrBackupInvalid, MaxBackupS3CA)
		}
	}

	return nil
}

// backupHost accepts a lowercase DNS name or a unicast IP address that is
// not loopback or unspecified.
func backupHost(h string) bool {
	if len(h) <= 253 && hostnameRe.MatchString(h) {
		return true
	}

	a, err := netip.ParseAddr(h)
	if err != nil || a.Zone() != "" || a.String() != h {
		return false
	}

	return !a.IsLoopback() && !a.IsUnspecified() && !a.IsMulticast() && !a.Is4In6()
}

// IsS3 reports whether the target is an S3 bucket.
func (t BackupTarget) IsS3() bool { return t.Kind == BackupKindS3 }

// Validate checks every field on its own.
func (t BackupTarget) Validate() error {
	switch t.Kind {
	case "", BackupKindSFTP:
	case BackupKindS3:
		if t.User != "" || t.Host != "" || t.Port != 0 || t.Path != "" {
			return fmt.Errorf("%w: an S3 target has no user, host, port or path", ErrBackupInvalid)
		}

		if t.S3 == nil {
			return fmt.Errorf("%w: an S3 target needs its bucket settings", ErrBackupInvalid)
		}

		return t.S3.Validate()
	default:
		return fmt.Errorf("%w: kind must be sftp or s3", ErrBackupInvalid)
	}

	switch {
	case t.S3 != nil:
		return fmt.Errorf("%w: an SFTP target has no S3 settings", ErrBackupInvalid)
	case !sftpUserRe.MatchString(t.User):
		return fmt.Errorf("%w: user", ErrBackupInvalid)
	case !backupHost(t.Host):
		return fmt.Errorf("%w: host must be a lowercase DNS name or an IP address", ErrBackupInvalid)
	case t.Port < 1 || t.Port > 65535:
		return fmt.Errorf("%w: port", ErrBackupInvalid)
	case !remotePathRe.MatchString(t.Path) || strings.Contains(t.Path, ".."):
		return fmt.Errorf("%w: path must be relative without dot-dot segments", ErrBackupInvalid)
	}

	return nil
}

// Repository is the restic repository URL of the target. For SFTP, restic
// drops the first slash after the port, so an absolute path is written
// with two. For S3 it is always HTTPS.
func (t BackupTarget) Repository() string {
	if t.IsS3() && t.S3 != nil {
		r := "s3:https://" + t.S3.Endpoint + "/" + t.S3.Bucket
		if t.S3.Prefix != "" {
			r += "/" + t.S3.Prefix
		}

		return r
	}

	return "sftp://" + t.User + "@" + net.JoinHostPort(t.Host, strconv.Itoa(t.Port)) + "/" + t.Path
}

// KnownHostsName is how ssh names the target in known_hosts; empty for S3,
// which has no host key.
func (t BackupTarget) KnownHostsName() string {
	if t.IsS3() {
		return ""
	}

	if t.Port == 22 {
		return t.Host
	}

	return "[" + t.Host + "]:" + strconv.Itoa(t.Port)
}

// BackupRetention is how many snapshots of each site and kind are kept.
// Hourly and Yearly were added later (ADR-0008, amendment 2026-11-25);
// settings written before that have neither and keep none.
type BackupRetention struct {
	Hourly  int `json:"hourly"`
	Daily   int `json:"daily"`
	Weekly  int `json:"weekly"`
	Monthly int `json:"monthly"`
	Yearly  int `json:"yearly"`
}

// Bounds of the adjustable values (ADR-0008, recommendation 3).
const (
	MaxBackupHourly    = 168
	MaxBackupDaily     = 90
	MaxBackupWeekly    = 52
	MaxBackupMonthly   = 120
	MaxBackupYearly    = 50
	MaxBackupReadParts = 120
)

// BackupIntervals are the allowed hours between two scheduled runs: the
// divisors of 24, so that runs fall on the same hours every day. 24 is the
// daily run in the window.
var BackupIntervals = []int{1, 2, 3, 4, 6, 8, 12, 24}

// ValidBackupInterval reports whether h is one of BackupIntervals.
func ValidBackupInterval(h int) bool {
	for _, v := range BackupIntervals {
		if v == h {
			return true
		}
	}

	return false
}

// BackupSettings is the complete backup configuration of a server. The
// panel holds the desired state, the agent writes it to its config
// directory.
type BackupSettings struct {
	Version   int             `json:"version"`
	Target    *BackupTarget   `json:"target,omitempty"` // nil: backups not set up
	Retention BackupRetention `json:"retention"`
	// IntervalHours is the time between two scheduled runs, one of
	// BackupIntervals. Settings without it run daily (24).
	IntervalHours int `json:"intervalHours"`
	// WindowStart and WindowEnd (hours, local time) bound the daily start;
	// the timer picks a random minute between them. They only apply to
	// IntervalHours 24.
	WindowStart int `json:"windowStart"`
	WindowEnd   int `json:"windowEnd"`
	// ReadParts: the monthly check reads 1/ReadParts of all data, a
	// different part each month. 0 turns the data check off.
	ReadParts int `json:"readParts"`
	// DeletedSiteDays removes the snapshots of a deleted site once its
	// newest one is that many days old; 0 keeps them until they are
	// deleted by hand (ADR-0074).
	DeletedSiteDays int `json:"deletedSiteDays"`
}

// BackupSettingsVersion is the current format of the settings.
const BackupSettingsVersion = 1

// UnmarshalJSON decodes strictly like every request, and fills in the
// fields that settings from before the hourly schedule lack: such a file
// or request runs daily.
func (s *BackupSettings) UnmarshalJSON(data []byte) error {
	type plain BackupSettings

	p := plain{IntervalHours: 24}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&p); err != nil {
		return err
	}

	*s = BackupSettings(p)

	return nil
}

// DefaultBackupSettings are the defaults Kim decided (2026-11-19).
func DefaultBackupSettings() BackupSettings {
	return BackupSettings{
		Version:       BackupSettingsVersion,
		Retention:     BackupRetention{Daily: 7, Weekly: 4, Monthly: 6},
		IntervalHours: 24,
		WindowStart:   1,
		WindowEnd:     5,
		ReadParts:     12,
	}
}

// Validate checks the whole configuration.
func (s BackupSettings) Validate() error {
	r := s.Retention

	switch {
	case s.Version != BackupSettingsVersion:
		return fmt.Errorf("%w: version %d", ErrBackupInvalid, s.Version)
	case r.Hourly < 0 || r.Hourly > MaxBackupHourly:
		return fmt.Errorf("%w: hourly must be 0 to %d", ErrBackupInvalid, MaxBackupHourly)
	case r.Daily < 1 || r.Daily > MaxBackupDaily:
		return fmt.Errorf("%w: daily must be 1 to %d", ErrBackupInvalid, MaxBackupDaily)
	case r.Weekly < 0 || r.Weekly > MaxBackupWeekly:
		return fmt.Errorf("%w: weekly must be 0 to %d", ErrBackupInvalid, MaxBackupWeekly)
	case r.Monthly < 0 || r.Monthly > MaxBackupMonthly:
		return fmt.Errorf("%w: monthly must be 0 to %d", ErrBackupInvalid, MaxBackupMonthly)
	case r.Yearly < 0 || r.Yearly > MaxBackupYearly:
		return fmt.Errorf("%w: yearly must be 0 to %d", ErrBackupInvalid, MaxBackupYearly)
	case !ValidBackupInterval(s.IntervalHours):
		return fmt.Errorf("%w: interval must be 1, 2, 3, 4, 6, 8, 12 or 24 hours", ErrBackupInvalid)
	case s.WindowStart < 0 || s.WindowStart > 23 || s.WindowEnd < 1 || s.WindowEnd > 24 || s.WindowEnd <= s.WindowStart:
		return fmt.Errorf("%w: window must be hours 0 to 24 with start before end", ErrBackupInvalid)
	case s.ReadParts < 0 || s.ReadParts > MaxBackupReadParts:
		return fmt.Errorf("%w: read parts must be 0 to %d", ErrBackupInvalid, MaxBackupReadParts)
	case s.DeletedSiteDays < 0 || s.DeletedSiteDays > MaxBackupDeletedSiteDays:
		return fmt.Errorf("%w: days to keep deleted sites must be 0 to %d", ErrBackupInvalid, MaxBackupDeletedSiteDays)
	}

	if s.Target != nil {
		return s.Target.Validate()
	}

	return nil
}

// MaxHostKey bounds the host key line of backup.hostkey.set.
const MaxHostKey = 4096

// BackupSetRequest replaces the backup settings. Changing the target's
// host or port drops the confirmed host key.
type BackupSetRequest struct {
	Settings BackupSettings `json:"settings"`
}

// Validate checks the settings.
func (r BackupSetRequest) Validate() error { return r.Settings.Validate() }

// BackupHostKeyRequest pins the target's SSH host key after the
// administrator confirmed its fingerprint. Key is one public key in
// authorized_keys form ("ssh-ed25519 AAAA...").
type BackupHostKeyRequest struct {
	Key string `json:"key"`
}

// Validate checks the size; the agent parses the key itself.
func (r BackupHostKeyRequest) Validate() error {
	if r.Key == "" || len(r.Key) > MaxHostKey {
		return fmt.Errorf("key: between 1 and %d bytes", MaxHostKey)
	}

	return nil
}

// BackupGetRequest has no parameters.
type BackupGetRequest struct{}

// Validate accepts the empty request.
func (BackupGetRequest) Validate() error { return nil }

// BackupInfo is the backup configuration without secrets.
type BackupInfo struct {
	Settings BackupSettings `json:"settings"`
	// PublicKey is the SSH key to add to the target account's
	// authorized_keys; empty until a target is set.
	PublicKey string `json:"publicKey"`
	// HostKey is the pinned host key's SHA256 fingerprint, empty if none.
	HostKey string `json:"hostKey"`
	// S3SecretSet: an S3 target's secret access key is stored.
	S3SecretSet bool `json:"s3SecretSet,omitempty"`
	// Ready: a target and its host key (SFTP) or secret (S3) are set; the
	// timer is on.
	Ready bool `json:"ready"`
	// Excluded are the sites left out of every run (ADR-0084), sorted by
	// name; never nil.
	Excluded []BackupExclusion `json:"excluded"`
}

// BackupExclusion is a site left out of the backups (ADR-0084) and when
// it was excluded.
type BackupExclusion struct {
	Site  string    `json:"site"`
	Since time.Time `json:"since"`
}

// BackupExcludeRequest excludes a site from the backups, or with Excluded
// false includes it again (ADR-0084). Excluding needs an existing site.
type BackupExcludeRequest struct {
	Site     string `json:"site"`
	Excluded bool   `json:"excluded"`
}

// Validate checks the site name.
func (r BackupExcludeRequest) Validate() error { return ValidateSiteUser(r.Site) }

// BackupExcludeResponse lists the excluded sites after the change.
type BackupExcludeResponse struct {
	Excluded []BackupExclusion `json:"excluded"`
}

// BackupRunRequest has no parameters.
type BackupRunRequest struct{}

// Validate accepts the empty request.
func (BackupRunRequest) Validate() error { return nil }

// BackupRunResponse is empty: the run continues in its own unit.
type BackupRunResponse struct{}

// BackupStatusRequest has no parameters.
type BackupStatusRequest struct{}

// Validate accepts the empty request.
func (BackupStatusRequest) Validate() error { return nil }

// BackupItemResult is the outcome of one item of the last run.
type BackupItemResult struct {
	Kind       string `json:"kind"` // files, db or panel
	Site       string `json:"site,omitempty"`
	Database   string `json:"database,omitempty"`
	SnapshotID string `json:"snapshotId,omitempty"`
	DataAdded  int64  `json:"dataAdded"`
	Files      int64  `json:"files"`
	Bytes      int64  `json:"bytes"`
	Partial    bool   `json:"partial,omitempty"`
	Error      string `json:"error,omitempty"`
	// At is set when a backup of the site on demand saved the item after
	// the run (ADR-0008 addendum 1); otherwise the run's Finished holds.
	At time.Time `json:"at,omitzero"`
}

// BackupStatus is the result of the last run.
type BackupStatus struct {
	Running       bool               `json:"running"`
	Started       time.Time          `json:"started,omitzero"`
	Finished      time.Time          `json:"finished,omitzero"`
	OK            bool               `json:"ok"`
	Error         string             `json:"error,omitempty"`
	Items         []BackupItemResult `json:"items"`
	LastPrune     time.Time          `json:"lastPrune,omitzero"`
	LastCheck     time.Time          `json:"lastCheck,omitzero"`
	LastReadCheck time.Time          `json:"lastReadCheck,omitzero"`
	MaintenanceOK bool               `json:"maintenanceOk"`
	Maintenance   string             `json:"maintenance,omitempty"`
	// Removed lists the snapshots of deleted sites the run removed, and
	// RemoveError why removing failed (ADR-0074).
	Removed     []BackupRemoved `json:"removed,omitempty"`
	RemoveError string          `json:"removeError,omitempty"`
	// RepoSize is the bytes all snapshots take in the target after the
	// last run, compressed and without duplicates; 0 when unknown.
	RepoSize int64 `json:"repoSize,omitempty"`
	// Skipped are the sites the last run left out because they are
	// excluded (ADR-0084).
	Skipped []string `json:"skipped,omitempty"`
}

// overdueMargin is how much later than the interval a run may finish
// before it counts as missing: 26 hours for the daily run (ADR-0008, 8).
const overdueMargin = 2 * time.Hour

// OverdueAfter is the age of the last finished run after which a run is
// missing: the interval plus two hours. A run never starts more than one
// interval after the previous one finished, as the timer keeps its fixed
// delay and a run that outlasts the interval only skips starts.
func (s BackupSettings) OverdueAfter() time.Duration {
	h := s.IntervalHours
	if !ValidBackupInterval(h) {
		h = 24
	}

	return time.Duration(h)*time.Hour + overdueMargin
}

// BackupOverdue reports whether a scheduled run is missing at now: backups
// are set up, none is running, and the last one finished longer ago than
// OverdueAfter. Before the first run finished there is nothing to compare
// with, and the status shows "No backup yet" instead.
func BackupOverdue(s BackupSettings, ready bool, st BackupStatus, now time.Time) bool {
	return ready && !st.Running && !st.Finished.IsZero() && now.Sub(st.Finished) > s.OverdueAfter()
}

// BackupSnapshotsRequest asks for the snapshots of one site, or of the
// panel when Site is empty.
type BackupSnapshotsRequest struct {
	Site string `json:"site,omitempty"`
}

// Validate checks the site name.
func (r BackupSnapshotsRequest) Validate() error {
	if r.Site == "" {
		return nil
	}

	return ValidateSiteUser(r.Site)
}

// BackupSnapshot is one snapshot as of the end of the last run.
type BackupSnapshot struct {
	ID       string    `json:"id"`
	Time     time.Time `json:"time"`
	Kind     string    `json:"kind"`
	Database string    `json:"database,omitempty"`
	// Bytes and Files are the size of the content, 0 when unknown.
	Bytes int64 `json:"bytes,omitempty"`
	Files int64 `json:"files,omitempty"`
	// Reason is "pre-restore" for the safety snapshot a restore in place
	// takes first, empty for scheduled and on-demand backups.
	Reason string `json:"reason,omitempty"`
	// Backup is the id of the first snapshot of the backup this snapshot
	// belongs to: the site's files and its databases of one run form one
	// backup (ADR-0008 addendum 2). Set by GroupBackups.
	Backup string `json:"backup,omitempty"`
	// CopyOnly: this database snapshot cannot be restored in place,
	// because the database is on another server or no longer the site's
	// (ADR-0008 addendum 1, question 3).
	CopyOnly bool `json:"copyOnly,omitempty"`
}

// BackupSitesRequest asks for every site name that has snapshots.
type BackupSitesRequest struct{}

// Validate accepts every request.
func (BackupSitesRequest) Validate() error { return nil }

// BackupSiteSummary is one site name in the snapshot list of the last run.
// Exists reports whether the agent still has a site of that name.
type BackupSiteSummary struct {
	Site      string    `json:"site"`
	Exists    bool      `json:"exists"`
	Snapshots int       `json:"snapshots"`
	Oldest    time.Time `json:"oldest"`
	Newest    time.Time `json:"newest"`
}

// BackupSitesResponse lists site names with snapshots, sorted by name,
// and the snapshots marked for removal.
type BackupSitesResponse struct {
	Sites []BackupSiteSummary `json:"sites"`
	Marks []BackupForgetMark  `json:"marks"`
}

// MaxBackupDeletedSiteDays bounds DeletedSiteDays: ten years.
const MaxBackupDeletedSiteDays = 3650

// BackupForgetRequest marks the snapshots of a deleted site for removal by
// the next backup run (ADR-0074, decided by Kim 2026-11-26). With Before,
// only those taken before it: an earlier site whose name a newer site
// took. Cancel drops the mark again.
type BackupForgetRequest struct {
	Site   string    `json:"site"`
	Before time.Time `json:"before,omitzero"`
	Cancel bool      `json:"cancel,omitempty"`
}

// Validate checks the site name.
func (r BackupForgetRequest) Validate() error { return ValidateSiteUser(r.Site) }

// BackupForgetMark is one site whose snapshots the next run removes.
type BackupForgetMark struct {
	Site      string    `json:"site"`
	Before    time.Time `json:"before,omitzero"`
	Requested time.Time `json:"requested"`
}

// Covers reports whether the mark takes a snapshot of site taken at t.
func (m BackupForgetMark) Covers(site string, t time.Time) bool {
	return m.Site == site && (m.Before.IsZero() || t.Before(m.Before))
}

// BackupForgetResponse lists the marks after the change.
type BackupForgetResponse struct {
	Marks []BackupForgetMark `json:"marks"`
}

// BackupRemoved is what a run removed of one site's snapshots: marked by
// hand, or Expired after DeletedSiteDays.
type BackupRemoved struct {
	Site      string `json:"site"`
	Snapshots int    `json:"snapshots"`
	Expired   bool   `json:"expired,omitempty"`
}

// BackupSnapshotsResponse lists snapshots, newest first.
type BackupSnapshotsResponse struct {
	Snapshots []BackupSnapshot `json:"snapshots"`
}

// Backup operations (ADR-0008). The agent has no network access, so
// everything that talks to the target happens in hostashi-backup.service;
// these operations configure it, start it and read its results.
var (
	BackupSet       = agentrpc.Op[BackupSetRequest, BackupInfo]{Name: "backup.set"}
	BackupHostKey   = agentrpc.Op[BackupHostKeyRequest, BackupInfo]{Name: "backup.hostkey.set"}
	BackupGet       = agentrpc.Op[BackupGetRequest, BackupInfo]{Name: "backup.get"}
	BackupRun       = agentrpc.Op[BackupRunRequest, BackupRunResponse]{Name: "backup.run"}
	BackupStatusGet = agentrpc.Op[BackupStatusRequest, BackupStatus]{Name: "backup.status"}
	BackupSnapshots = agentrpc.Op[BackupSnapshotsRequest, BackupSnapshotsResponse]{Name: "backup.snapshots"}
	// BackupTestStart starts a connection test in its own unit and
	// BackupTestGet reads its result (ADR-0081, recommendation 6).
	BackupTestStart = agentrpc.Op[BackupTestRequest, BackupTest]{Name: "backup.test"}
	BackupTestGet   = agentrpc.Op[BackupTestGetRequest, BackupTest]{Name: "backup.test.get"}
	// BackupSites lists the site names in the snapshot list, also of
	// deleted sites (ADR-0074).
	BackupSites = agentrpc.Op[BackupSitesRequest, BackupSitesResponse]{Name: "backup.sites"}
	// BackupForget marks or unmarks a deleted site's snapshots for removal
	// by the next run (ADR-0074).
	BackupForget = agentrpc.Op[BackupForgetRequest, BackupForgetResponse]{Name: "backup.forget"}
	// BackupExclude excludes a site from the backups or includes it again
	// (ADR-0084).
	BackupExclude = agentrpc.Op[BackupExcludeRequest, BackupExcludeResponse]{Name: "backup.exclude"}
)

var (
	snapshotIDRe = regexp.MustCompile(`^[0-9a-f]{64}$`)
	restoreIDRe  = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

// BackupRestoreRequest restores one snapshot of a site (its files or one
// database dump) into a new directory restore-<time> in the site's home,
// owned by the site user. Nothing live is overwritten (ADR-0008,
// recommendation 7).
//
// Target, if set and not Site, restores into another site instead. The
// agent allows that only for a snapshot whose site no longer exists
// (ADR-0074).
type BackupRestoreRequest struct {
	Site     string `json:"site"`
	Snapshot string `json:"snapshot"` // the full 64-digit id
	Target   string `json:"target,omitempty"`
	// Replace restores in place (ADR-0008 addendum 1): a safety snapshot
	// first, then files replace the live home, apart from the paths in
	// RestoreKeptDirs; a dump is only extracted, and the panel imports it
	// over the live database afterwards. Not for a deleted site's snapshot.
	Replace bool `json:"replace,omitempty"`
	// Include are further snapshots of the same backup to restore with
	// Snapshot (ADR-0008 addendum 2): at most one files snapshot in all,
	// and the site's databases.
	Include []string `json:"include,omitempty"`
}

// MaxRestoreParts is the most snapshots one restore takes.
const MaxRestoreParts = 32

// Validate checks the site names and the id's form.
func (r BackupRestoreRequest) Validate() error {
	if err := ValidateSiteUser(r.Site); err != nil {
		return err
	}

	if r.Target != "" {
		if err := ValidateSiteUser(r.Target); err != nil {
			return fmt.Errorf("target: %w", err)
		}
	}

	if !snapshotIDRe.MatchString(r.Snapshot) {
		return errors.New("snapshot: must be the full id of 64 hex digits")
	}

	if r.Replace && r.Target != "" && r.Target != r.Site {
		return errors.New("replace: only into the snapshot's own site")
	}

	if len(r.Include) >= MaxRestoreParts {
		return fmt.Errorf("include: at most %d snapshots", MaxRestoreParts-1)
	}

	seen := map[string]bool{r.Snapshot: true}

	for _, id := range r.Include {
		if !snapshotIDRe.MatchString(id) {
			return errors.New("include: each must be the full id of 64 hex digits")
		}

		if seen[id] {
			return errors.New("include: a snapshot is named twice")
		}

		seen[id] = true
	}

	return nil
}

// RestoreKeptDirs are the entries of a home that a restore in place leaves
// as they are (ADR-0008 addendum 1): the site's SSH keys and the PHP
// sessions, besides earlier restores (RestoreDirPrefix). Of the Git deploy
// folder, RestoreKeptDeployDirs stay the live ones; the releases come from
// the snapshot.
var (
	RestoreKeptDirs       = []string{".ssh", ".sessions"}
	RestoreKeptDeployDirs = []string{DeployCacheDir, DeployResultsDir}
)

// ReplaceExternalMessage is the fixed message of a refused restore in
// place of a database on an external server.
const ReplaceExternalMessage = "a database on an external server is restored as a copy only"

// NotOneBackupMessage is the fixed message of a refused restore of
// snapshots that are not of one backup (ADR-0008 addendum 2).
const NotOneBackupMessage = "the snapshots are not of one backup"

// RestoreSafetyTag marks the snapshot a restore in place takes before it
// replaces anything. As an extra tag it puts the snapshot into a retention
// group of its own, so a later backup on the same day cannot push it out.
const RestoreSafetyTag = "reason:pre-restore"

// States of a restore.
const (
	RestoreQueued  = "queued"
	RestoreRunning = "running"
	RestoreDone    = "done"
	RestoreFailed  = "failed"
)

// BackupRestore is one restore and how it went.
type BackupRestore struct {
	ID string `json:"id"`
	// Site is the site restored into; Source, when set, is the deleted
	// site the snapshot was taken of (ADR-0074).
	Site     string `json:"site"`
	Source   string `json:"source,omitempty"`
	Snapshot string `json:"snapshot"`
	Kind     string `json:"kind"` // files or db
	Database string `json:"database,omitempty"`
	// Dir is the new directory, relative to the site's home.
	Dir string `json:"dir"`
	// DumpFile is the name of a database dump in Dir once the restore
	// ran: <database>.sql or, for PostgreSQL, <database>.dump. Empty for
	// files and for restores made before it was recorded.
	DumpFile string `json:"dumpFile,omitempty"`
	// Replace: a restore in place; SafetySnapshot is the id of the
	// snapshot taken before (ADR-0008 addendum 1).
	Replace        bool      `json:"replace,omitempty"`
	SafetySnapshot string    `json:"safetySnapshot,omitempty"`
	State          string    `json:"state"`
	Created        time.Time `json:"created"`
	Started        time.Time `json:"started,omitzero"`
	Finished       time.Time `json:"finished,omitzero"`
	Files          int64     `json:"files"`
	Bytes          int64     `json:"bytes"`
	// Skipped counts entries a site directory cannot hold, such as device
	// files; they are left out.
	Skipped int64  `json:"skipped,omitempty"`
	Error   string `json:"error,omitempty"`
	// Parts are the snapshots of the restore (ADR-0008 addendum 2): the
	// files first, then the databases, each with its progress while the
	// restore runs. The fields above describe the first part, apart from
	// Files, Bytes and Skipped, which count all of them. Empty in records
	// made before the addendum.
	Parts []BackupRestorePart `json:"parts,omitempty"`
}

// BackupRestorePart is one snapshot of a restore of several.
type BackupRestorePart struct {
	Snapshot string `json:"snapshot"`
	Kind     string `json:"kind"` // files or db
	Database string `json:"database,omitempty"`
	// Dir is where this part went, relative to the site's home.
	Dir            string `json:"dir"`
	DumpFile       string `json:"dumpFile,omitempty"`
	SafetySnapshot string `json:"safetySnapshot,omitempty"`
	Files          int64  `json:"files"`
	Bytes          int64  `json:"bytes"`
	Skipped        int64  `json:"skipped,omitempty"`
	// Restored: the part is written; for files in place, also swapped
	// into the home.
	Restored bool `json:"restored,omitempty"`
}

// RestoreParts returns the parts of r: Parts, or for a restore of one
// snapshot that snapshot as the only part.
func (r BackupRestore) RestoreParts() []BackupRestorePart {
	if len(r.Parts) > 0 {
		return r.Parts
	}

	return []BackupRestorePart{{
		Snapshot: r.Snapshot, Kind: r.Kind, Database: r.Database, Dir: r.Dir, DumpFile: r.DumpFile,
		SafetySnapshot: r.SafetySnapshot, Files: r.Files, Bytes: r.Bytes, Skipped: r.Skipped,
	}}
}

// BackupRestoreGetRequest asks for one restore.
type BackupRestoreGetRequest struct {
	ID string `json:"id"`
}

// Validate checks the id's form.
func (r BackupRestoreGetRequest) Validate() error {
	if !restoreIDRe.MatchString(r.ID) {
		return errors.New("id: must be 16 hex digits")
	}

	return nil
}

// Restore operations. The restore itself runs in hostashi-restore@<id>,
// because the agent has no network access.
var (
	BackupRestoreStart = agentrpc.Op[BackupRestoreRequest, BackupRestore]{Name: "backup.restore"}
	BackupRestoreGet   = agentrpc.Op[BackupRestoreGetRequest, BackupRestore]{Name: "backup.restore.get"}
)

// Results of a connection test (ADR-0081, recommendation 6).
const (
	BackupTestReady         = "ready"         // the repository exists and the password opens it
	BackupTestEmpty         = "empty"         // reachable; the first run creates the repository
	BackupTestAuth          = "auth"          // the key or login was refused
	BackupTestNotFound      = "notFound"      // the bucket or directory does not exist
	BackupTestTLS           = "tls"           // the certificate was not trusted
	BackupTestNetwork       = "network"       // the target did not answer
	BackupTestWrongPassword = "wrongPassword" // a repository exists, but not for this password
	BackupTestHostKey       = "hostKey"       // the SFTP host key does not match the pinned one
	BackupTestError         = "error"         // anything else; Message says what
)

// BackupTestRequest starts a connection test. Without a target it tests
// the saved one. An S3 target can be tested before it is saved; its secret
// may be empty to use the stored one of the same access key ID. An SFTP
// target is tested only as saved, because it needs its pinned host key.
type BackupTestRequest struct {
	Target *BackupTarget `json:"target,omitempty"`
}

// Validate checks the target.
func (r BackupTestRequest) Validate() error {
	if r.Target == nil {
		return nil
	}

	if !r.Target.IsS3() {
		return fmt.Errorf("%w: only an S3 target is tested before it is saved", ErrBackupInvalid)
	}

	return r.Target.Validate()
}

// BackupTestGetRequest has no parameters.
type BackupTestGetRequest struct{}

// Validate accepts the empty request.
func (BackupTestGetRequest) Validate() error { return nil }

// BackupTest is the last connection test. Repository names what was
// tested, without secrets; Message is restic's short error text.
type BackupTest struct {
	Running    bool      `json:"running"`
	Started    time.Time `json:"started,omitzero"`
	Finished   time.Time `json:"finished,omitzero"`
	Repository string    `json:"repository,omitempty"`
	Result     string    `json:"result,omitempty"`
	Message    string    `json:"message,omitempty"`
}
