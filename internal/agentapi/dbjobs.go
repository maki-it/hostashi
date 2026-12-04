// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// MaxDumpPathLen bounds a dump path relative to the site home.
const MaxDumpPathLen = 255

var (
	dumpComponentRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	jobIDRe         = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

// ValidateDumpPath accepts a relative path below the site home that ends in
// .sql or .sql.gz. Components may not start with a dot or dash, so "..",
// hidden files and option-like names are out.
func ValidateDumpPath(p string) error {
	if !strings.HasSuffix(p, ".sql") && !strings.HasSuffix(p, ".sql.gz") {
		return errors.New("path: must end in .sql or .sql.gz")
	}

	return validateDumpComponents(p)
}

// PGCustomSuffix marks a dump in pg_dump's custom format.
const PGCustomSuffix = ".dump"

// ValidatePGDumpPath is ValidateDumpPath for a PostgreSQL database
// (ADR-0051), which also takes a custom-format dump ending in .dump.
func ValidatePGDumpPath(p string) error {
	if !strings.HasSuffix(p, PGCustomSuffix) {
		return ValidateDumpPath(p)
	}

	return validateDumpComponents(p)
}

func validateDumpComponents(p string) error {
	if p == "" || len(p) > MaxDumpPathLen {
		return fmt.Errorf("path: must have 1 to %d characters", MaxDumpPathLen)
	}

	for c := range strings.SplitSeq(p, "/") {
		if !dumpComponentRe.MatchString(c) {
			return fmt.Errorf("path: component %q must match %s", c, dumpComponentRe)
		}
	}

	return nil
}

// Job states.
const (
	JobRunning = "running"
	JobDone    = "done"
	JobFailed  = "failed"
)

// DBJob is the state of an import or export.
type DBJob struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // "import", "export" or "copy"
	Database string `json:"database"`
	// Source is the database a copy reads (ADR-0070); Database is the one
	// it loads into.
	Source  string `json:"source,omitempty"`
	Path    string `json:"path"`
	AsOwner bool   `json:"asOwner,omitempty"`
	// Size and Read are, for an import, the size of the dump file and how
	// much of it the job has read: its progress.
	Size     int64     `json:"size,omitempty"`
	Read     int64     `json:"read,omitempty"`
	State    string    `json:"state"`
	Error    string    `json:"error,omitempty"` // fixed text, at most a line number and an error code
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitzero"`
}

// DBDumpRequest names a database and a dump file relative to its site's home.
type DBDumpRequest struct {
	Database string `json:"database"`
	Path     string `json:"path"`
	// AsOwner loads an import as the database's owner account and strips
	// the dump's DEFINER clauses, so views, triggers and routines from
	// another server keep working (ADR-0030). Only for db.import.
	AsOwner bool `json:"asOwner,omitempty"`
	// Replace empties the database before the import: it is dropped and
	// created again with its character set and collation; its accounts
	// and grants stay (ADR-0008 addendum 1). Only for db.import.
	Replace bool `json:"replace,omitempty"`
}

// Validate checks the request.
func (r DBDumpRequest) Validate() error {
	if err := ValidateDBName(r.Database); err != nil {
		return err
	}

	return ValidateDumpPath(r.Path)
}

// DBImport starts reading a dump into the database. The file must belong to
// the site user. It answers at once with the running job.
var DBImport = agentrpc.Op[DBDumpRequest, DBJob]{Name: "db.import"}

// DBExport starts writing the database into a new file, owned by the site
// user. An existing file is never replaced.
var DBExport = agentrpc.Op[DBDumpRequest, DBJob]{Name: "db.export"}

// DBJobRequest asks for one job.
type DBJobRequest struct {
	ID string `json:"id"`
}

// Validate checks the request.
func (r DBJobRequest) Validate() error {
	if !jobIDRe.MatchString(r.ID) {
		return fmt.Errorf("id: must match %s", jobIDRe)
	}

	return nil
}

// DBJobStatus reports a job the agent still remembers.
var DBJobStatus = agentrpc.Op[DBJobRequest, DBJob]{Name: "db.job"}

// DBCopyRequest names two local databases: the source is dumped as its
// site's user, the dump is loaded into the target as the target's owner
// account with DEFINER clauses stripped (ADR-0070, ADR-0030). The target
// must exist; tables of the same name are replaced.
type DBCopyRequest struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// Validate checks the names.
func (r DBCopyRequest) Validate() error {
	if err := ValidateDBName(r.Source); err != nil {
		return fmt.Errorf("source: %w", err)
	}

	if err := ValidateDBName(r.Target); err != nil {
		return fmt.Errorf("target: %w", err)
	}

	if r.Source == r.Target {
		return errors.New("target: must differ from the source")
	}

	return nil
}

// DBCopy starts copying one local database into another. It answers at
// once with the running job; DBJobStatus reports it.
var DBCopy = agentrpc.Op[DBCopyRequest, DBJob]{Name: "db.copy"}
