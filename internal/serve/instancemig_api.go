// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/backup"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/openapi"
	"github.com/maki-it/hostashi/internal/store"
)

// InstanceMigration is both sides of moving a whole instance to a new
// server (ADR-0094). On the old server: the grant (one locked key line for
// the new server) and the export it reads. On the new server: its key, the
// old server's address and the pinned host key.
type InstanceMigration interface {
	Grant(ctx context.Context) (agentapi.InstanceMigrationGrant, error)
	Allow(ctx context.Context, req agentapi.InstanceMigrationAllowRequest) (agentapi.InstanceMigrationGrant, error)
	Revoke(ctx context.Context) (agentapi.InstanceMigrationGrant, error)
	// Freeze makes this the frozen old server (ADR-0094 Addendum 1) and
	// reports whether it was frozen already; Unfreeze ends that, Frozen
	// reads it.
	Freeze(ctx context.Context, actor, peer string) (bool, error)
	Unfreeze(ctx context.Context) (bool, error)
	Frozen(ctx context.Context) (bool, error)
	// Finished reports whether this old server finished its migration.
	Finished(ctx context.Context) (bool, error)
	// StopBackups turns the old server's backups off and MarkFinished
	// records that the new server took over (ADR-0094 Decision 4, step
	// 5): the old panel stays frozen and its cron jobs pause.
	StopBackups(ctx context.Context) error
	MarkFinished(ctx context.Context, actor string) error
	// Export writes the snapshot and manifest the new server reads;
	// RemoveExport deletes them.
	Export(ctx context.Context) (instancemig.Manifest, error)
	RemoveExport() error

	Source(ctx context.Context) (agentapi.InstanceSourceInfo, error)
	SetSource(ctx context.Context, req agentapi.InstanceSourceSetRequest) (agentapi.InstanceSourceInfo, error)
	SetSourceHostKey(ctx context.Context, key string) (agentapi.InstanceSourceInfo, error)
	DeleteSource(ctx context.Context) (agentapi.InstanceSourceInfo, error)

	// StartImport, ImportStatus and ApplyImport bring the old panel's
	// state to the new server; actor is the name the migration row keeps.
	StartImport(ctx context.Context, actor string) (InstanceImportStatus, error)
	ImportStatus(ctx context.Context) (InstanceImportStatus, error)
	ApplyImport(ctx context.Context) (InstanceImportStatus, error)
	// Resume starts the steps after the import again where they stopped.
	Resume(ctx context.Context) (InstanceImportStatus, error)
	// StartFinal copies sites, or every site when empty, once more: the
	// final sync (ADR-0094 Addendum 1).
	StartFinal(ctx context.Context, sites []string) (InstanceImportStatus, error)
	// CloseImport ends the migration on this server: it takes over.
	CloseImport(ctx context.Context) (InstanceImportStatus, error)
}

// RPCInstanceMigration talks to the agent and writes the export with the
// panel's own database.
type RPCInstanceMigration struct {
	C *agentrpc.Client
	// DB is the panel database; Dir the export directory (created 0700);
	// Version this build's version.
	DB      instancemig.Source
	Dir     string
	Version string
	// Panel is the panel database on the new server; ImportDir the
	// directory the import job fills (agentapi.InstanceImportDir on a
	// server). Jobs replaces the agent calls of the import (tests).
	Panel     InstancePanel
	ImportDir string
	Jobs      InstanceImportJobs
	// Certs takes the old server's certificates over after the import,
	// Sites builds the sites, Files copies their homes; Runner runs that
	// in the background.
	Certs  InstanceCerts
	Sites  InstanceSites
	Files  InstanceFiles
	Runner *InstanceRunner
	// Backups replaces turning the backups off on Finish (tests).
	Backups func(ctx context.Context) error
	// PoolPaths replaces the agent's pool list for the export (tests).
	PoolPaths func(ctx context.Context) (map[string]string, error)
}

// Grant implements InstanceMigration.
func (m RPCInstanceMigration) Grant(ctx context.Context) (agentapi.InstanceMigrationGrant, error) {
	return agentapi.InstanceMigrationGet.Call(ctx, m.C, agentapi.InstanceMigrationGetRequest{})
}

// Allow implements InstanceMigration.
func (m RPCInstanceMigration) Allow(ctx context.Context, req agentapi.InstanceMigrationAllowRequest) (agentapi.InstanceMigrationGrant, error) {
	return agentapi.InstanceMigrationAllow.Call(ctx, m.C, req)
}

// Revoke implements InstanceMigration.
func (m RPCInstanceMigration) Revoke(ctx context.Context) (agentapi.InstanceMigrationGrant, error) {
	return agentapi.InstanceMigrationRevoke.Call(ctx, m.C, agentapi.InstanceMigrationRevokeRequest{})
}

// Export implements InstanceMigration.
func (m RPCInstanceMigration) Export(ctx context.Context) (instancemig.Manifest, error) {
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return instancemig.Manifest{}, err
	}

	pools, err := m.poolPaths(ctx)
	if err != nil {
		return instancemig.Manifest{}, err
	}

	return instancemig.Prepare(ctx, m.DB, m.Dir, m.Version, pools, time.Now())
}

// poolPaths maps this server's storage pools to their paths.
func (m RPCInstanceMigration) poolPaths(ctx context.Context) (map[string]string, error) {
	if m.PoolPaths != nil {
		return m.PoolPaths(ctx)
	}

	res, err := agentapi.PoolList.Call(ctx, m.C, agentapi.PoolListRequest{})
	if err != nil {
		return nil, err
	}

	out := make(map[string]string, len(res.Pools))
	for _, p := range res.Pools {
		out[p.Name] = p.Path
	}

	return out, nil
}

// Errors of the old server's side.
var (
	errFinished     = errors.New("this server finished its migration: the new server took over")
	errFinishNotDue = errors.New("only the frozen old server of a migration finishes it, after the new server closed it")
	// errFinishCron: the old server finished, but its cron jobs did not
	// all go out paused.
	errFinishCron = errors.New("the cron jobs were not all paused")
)

// errFreezeTarget: the new server of an open migration is no old server.
var errFreezeTarget = errors.New("this server is the new server of an open instance migration; close or cancel that first")

// Freeze implements InstanceMigration.
func (m RPCInstanceMigration) Freeze(ctx context.Context, actor, peer string) (bool, error) {
	st, err := m.state(ctx)
	if err != nil {
		return false, err
	}

	if st.Role == store.InstanceTarget && st.State != store.InstanceClosed {
		return false, errFreezeTarget
	}

	if st.Role == store.InstanceSource && st.State == store.InstanceFinished {
		return false, errFinished
	}

	if st.Role == store.InstanceSource && st.State == store.InstanceFrozen {
		return true, nil
	}

	row := store.InstanceMigration{Role: store.InstanceSource, State: store.InstanceFrozen, Peer: peer, Actor: actor}

	return false, m.Panel.SetInstanceMigrationState(ctx, row, time.Now())
}

// Unfreeze implements InstanceMigration: the frozen old server's row
// goes; it reports whether it went. A finished old server stays frozen.
func (m RPCInstanceMigration) Unfreeze(ctx context.Context) (bool, error) {
	st, err := m.state(ctx)
	if err != nil || st.Role != store.InstanceSource || st.State != store.InstanceFrozen {
		return false, err
	}

	return true, m.Panel.DeleteInstanceMigrationState(ctx)
}

// Frozen implements InstanceMigration: frozen, or finished.
func (m RPCInstanceMigration) Frozen(ctx context.Context) (bool, error) {
	st, err := m.state(ctx)

	return st.Role == store.InstanceSource && (st.State == store.InstanceFrozen || st.State == store.InstanceFinished), err
}

// Finished implements InstanceMigration.
func (m RPCInstanceMigration) Finished(ctx context.Context) (bool, error) {
	st, err := m.state(ctx)

	return st.Role == store.InstanceSource && st.State == store.InstanceFinished, err
}

// StopBackups implements InstanceMigration: the target goes from the
// settings, which stops the timer; the repository password and the SSH
// key stay on the server, as with every removed target.
func (m RPCInstanceMigration) StopBackups(ctx context.Context) error {
	if m.Backups != nil {
		return m.Backups(ctx)
	}

	info, err := agentapi.BackupGet.Call(ctx, m.C, agentapi.BackupGetRequest{})
	if err != nil || info.Settings.Target == nil {
		return err
	}

	s := info.Settings
	s.Target = nil

	_, err = agentapi.BackupSet.Call(ctx, m.C, agentapi.BackupSetRequest{Settings: s})

	return err
}

// MarkFinished implements InstanceMigration. The cron jobs go out again,
// paused now; a failure there is logged, the state is recorded anyway.
func (m RPCInstanceMigration) MarkFinished(ctx context.Context, actor string) error {
	st, err := m.state(ctx)
	if err != nil {
		return err
	}

	if st.Role != store.InstanceSource || st.State != store.InstanceFrozen {
		return errFinishNotDue
	}

	st.State, st.Actor = store.InstanceFinished, actor
	if err := m.Panel.SetInstanceMigrationState(ctx, st, time.Now()); err != nil {
		return err
	}

	if m.Sites == nil {
		return nil
	}

	if err := m.Sites.SyncCron(ctx); err != nil {
		return fmt.Errorf("%w: %w", errFinishCron, err)
	}

	return nil
}

// RemoveExport implements InstanceMigration.
func (m RPCInstanceMigration) RemoveExport() error {
	var errs []error

	for _, name := range []string{instancemig.SnapshotFile, instancemig.ManifestFile} {
		if err := os.Remove(filepath.Join(m.Dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// Source implements InstanceMigration.
func (m RPCInstanceMigration) Source(ctx context.Context) (agentapi.InstanceSourceInfo, error) {
	return agentapi.InstanceSourceGet.Call(ctx, m.C, agentapi.InstanceSourceGetRequest{})
}

// SetSource implements InstanceMigration.
func (m RPCInstanceMigration) SetSource(ctx context.Context, req agentapi.InstanceSourceSetRequest) (agentapi.InstanceSourceInfo, error) {
	return agentapi.InstanceSourceSet.Call(ctx, m.C, req)
}

// SetSourceHostKey implements InstanceMigration.
func (m RPCInstanceMigration) SetSourceHostKey(ctx context.Context, key string) (agentapi.InstanceSourceInfo, error) {
	return agentapi.InstanceSourceHostKey.Call(ctx, m.C, agentapi.InstanceSourceHostKeyRequest{Key: key})
}

// DeleteSource implements InstanceMigration.
func (m RPCInstanceMigration) DeleteSource(ctx context.Context) (agentapi.InstanceSourceInfo, error) {
	return agentapi.InstanceSourceDelete.Call(ctx, m.C, agentapi.InstanceSourceDeleteRequest{})
}

// instanceGrantRequest is what the old panel's form sends: the code the
// new panel shows, the new server's address and the days until expiry.
type instanceGrantRequest struct {
	Code string `json:"code"`
	From string `json:"from"`
	Days int    `json:"days,omitempty"`
}

// instanceGrantJSON is the grant, whether this panel is frozen (ADR-0094
// Addendum 1) and, after a new grant, the export it reads.
type instanceGrantJSON struct {
	agentapi.InstanceMigrationGrant

	Frozen bool `json:"frozen"`
	// Finished: this old server finished its migration; it stays frozen.
	Finished bool                  `json:"finished,omitempty"`
	Export   *instancemig.Manifest `json:"export,omitempty"`
}

func instanceFail(log *slog.Logger, w http.ResponseWriter, err error, what string) {
	var ae *agentrpc.Error

	switch {
	case errors.Is(err, agentapi.ErrMigrationRejected), errors.Is(err, agentapi.ErrSourceInvalid):
		writeError(w, http.StatusUnprocessableEntity, "invalid_argument", err.Error())
	case errors.Is(err, backup.ErrBadHostKey):
		writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "host key must be one Ed25519, ECDSA or RSA (3072 bits or more) public key")
	case errors.As(err, &ae) && ae.Code == agentrpc.CodeInvalidArgument:
		writeError(w, http.StatusUnprocessableEntity, "invalid_argument", ae.Message)
	case errors.As(err, &ae) && ae.Code == agentrpc.CodePrecondition:
		writeError(w, http.StatusConflict, "no_source", ae.Message)
	case errors.As(err, &ae) && ae.Code == agentrpc.CodeConflict:
		writeError(w, http.StatusConflict, "busy", ae.Message)
	case errors.Is(err, errFreezeBusy):
		writeError(w, http.StatusConflict, "busy", err.Error())
	case errors.Is(err, errFinished):
		writeError(w, http.StatusConflict, "instance_finished", err.Error())
	case errors.Is(err, errFinishNotDue):
		writeError(w, http.StatusConflict, "finish_not_due", err.Error())
	case errors.Is(err, errFreezeTarget):
		writeError(w, http.StatusConflict, "instance_target", err.Error())
	case errors.Is(err, errInstanceImported):
		writeError(w, http.StatusConflict, "already_imported", err.Error())
	case errors.Is(err, store.ErrInstanceNotEmpty):
		writeError(w, http.StatusConflict, "target_not_empty", "this panel already has sites; an instance is only imported into a new, empty server")
	case errors.Is(err, errCloseNotDue):
		writeError(w, http.StatusConflict, "close_not_due", err.Error())
	case errors.Is(err, errNotSynced):
		writeError(w, http.StatusConflict, "final_sync_missing", err.Error())
	case errors.Is(err, errFinalSite):
		writeError(w, http.StatusUnprocessableEntity, "invalid_argument", err.Error())
	case errors.Is(err, errFinalNotDue):
		writeError(w, http.StatusConflict, "final_not_due", err.Error())
	case errors.Is(err, errFinalRunning):
		writeError(w, http.StatusConflict, "busy", err.Error())
	case errors.Is(err, errStepsNotDue):
		writeError(w, http.StatusConflict, "steps_not_due", err.Error())
	case errors.Is(err, errImportNotDone):
		writeError(w, http.StatusConflict, "import_not_done", err.Error())
	case errors.Is(err, errPreflight):
		writeError(w, http.StatusConflict, "preflight", err.Error())
	case errors.Is(err, store.ErrInstanceSnapshot):
		writeError(w, http.StatusUnprocessableEntity, "bad_snapshot", err.Error())
	default:
		siteFail(log, w, err, what)
	}
}

// registerInstanceMigration adds the routes of ADR-0094 for both sides.
// Every change is written to the audit log; responses never carry a
// private key.
func registerInstanceMigration(mux *routeMux, a authn, m InstanceMigration, aud auditor, log *slog.Logger) {
	audit := func(r *http.Request, uid int64, action, target string) {
		if err := aud.Audit(r.Context(), &uid, action, target, nil); err != nil {
			log.ErrorContext(r.Context(), "audit log", "action", action, "err", err)
		}
	}

	const grant = "/api/v1/migrations/instance/grant"

	mux.Op("GET "+grant, openapi.Operation{
		ID: "getInstanceMigrationGrant", Tag: "migrations", Summary: "Get the grant that lets a new server read this one, and whether this panel is frozen", Out: instanceGrantJSON{},
	}, a.allow("migrations:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		g, err := m.Grant(r.Context())
		if err != nil {
			instanceFail(log, w, err, "read migration grant")

			return
		}

		frozen, err := m.Frozen(r.Context())
		if err != nil {
			instanceFail(log, w, err, "read migration freeze")

			return
		}

		finished, err := m.Finished(r.Context())
		if err != nil {
			instanceFail(log, w, err, "read migration freeze")

			return
		}

		writeJSON(w, http.StatusOK, instanceGrantJSON{InstanceMigrationGrant: g, Frozen: frozen, Finished: finished})
	}))

	// The panel freezes first and waits for changes already running, so
	// the snapshot is the final panel state (ADR-0094 Addendum 1). The
	// export is written next: the new server must never find a key that
	// works but nothing to read. A failure undoes what this request did.
	mux.Op("PUT "+grant, openapi.Operation{
		ID: "allowInstanceMigration", Tag: "migrations", Summary: "Freeze this panel and let a new Hostashi server read this one for a limited time", In: instanceGrantRequest{}, Out: instanceGrantJSON{},
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in instanceGrantRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		key, err := agentapi.DecodeMigrationCode(in.Code)
		if err != nil {
			instanceFail(log, w, err, "allow migration")

			return
		}

		req := agentapi.InstanceMigrationAllowRequest{PublicKey: key, From: in.From, Days: in.Days}
		if err := req.Validate(); err != nil {
			instanceFail(log, w, err, "allow migration")

			return
		}

		was, err := m.Freeze(r.Context(), p.User.Username, req.From)
		if err != nil {
			instanceFail(log, w, err, "freeze panel")

			return
		}

		undo := func(ctx context.Context, export bool) {
			ctx = context.WithoutCancel(ctx)

			if export {
				if rerr := m.RemoveExport(); rerr != nil {
					log.ErrorContext(ctx, "remove migration export", "err", rerr)
				}
			}

			if was {
				return
			}

			if _, uerr := m.Unfreeze(ctx); uerr != nil {
				log.ErrorContext(ctx, "unfreeze panel", "err", uerr)
			}
		}

		dctx, cancel := context.WithTimeout(r.Context(), freezeDrainTimeout)
		err = mux.freeze.drain(dctx)

		cancel()

		if err != nil {
			undo(r.Context(), false)
			instanceFail(log, w, err, "freeze panel")

			return
		}

		man, err := m.Export(r.Context())
		if err != nil {
			undo(r.Context(), false)
			instanceFail(log, w, err, "write migration export")

			return
		}

		g, err := m.Allow(r.Context(), req)
		if err != nil {
			undo(r.Context(), true)
			instanceFail(log, w, err, "allow migration")

			return
		}

		if !was {
			audit(r, p.User.ID, "instance.migration.freeze", g.From)
		}

		audit(r, p.User.ID, "instance.migration.allow", g.From)
		writeJSON(w, http.StatusOK, instanceGrantJSON{InstanceMigrationGrant: g, Frozen: true, Export: &man})
	}))

	mux.Op("DELETE "+grant, openapi.Operation{
		ID: "revokeInstanceMigration", Tag: "migrations", Summary: "Cancel the migration on this server: stop letting the new server read it and unfreeze its panel", Out: instanceGrantJSON{},
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		g, err := m.Revoke(r.Context())
		if err != nil {
			instanceFail(log, w, err, "revoke migration")

			return
		}

		if err := m.RemoveExport(); err != nil {
			instanceFail(log, w, err, "remove migration export")

			return
		}

		thawed, err := m.Unfreeze(r.Context())
		if err != nil {
			instanceFail(log, w, err, "unfreeze panel")

			return
		}

		if thawed {
			audit(r, p.User.ID, "instance.migration.unfreeze", "")
		}

		frozen, err := m.Frozen(r.Context())
		if err != nil {
			instanceFail(log, w, err, "read migration freeze")

			return
		}

		audit(r, p.User.ID, "instance.migration.revoke", "")
		writeJSON(w, http.StatusOK, instanceGrantJSON{InstanceMigrationGrant: g, Frozen: frozen})
	}))

	// Finish is the old server's last step, after the new server closed
	// the migration: no more backups or cron jobs here, the key and the
	// dump user go, the panel stays frozen. Backups stop first: from the
	// close on, the new server writes to the same repository.
	mux.Op("POST /api/v1/migrations/instance/finish", openapi.Operation{
		ID: "finishInstanceMigration", Tag: "migrations",
		Summary: "Retire this server after the new one took over: stop its backups and cron jobs and remove the new server's access",
		Out:     instanceGrantJSON{},
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		frozen, err := m.Frozen(r.Context())
		if err != nil {
			instanceFail(log, w, err, "read migration freeze")

			return
		}

		if !frozen {
			instanceFail(log, w, errFinishNotDue, "finish migration")

			return
		}

		if err := m.StopBackups(r.Context()); err != nil {
			instanceFail(log, w, err, "stop backups")

			return
		}

		g, err := m.Revoke(r.Context())
		if err != nil {
			instanceFail(log, w, err, "revoke migration")

			return
		}

		if err := m.RemoveExport(); err != nil {
			instanceFail(log, w, err, "remove migration export")

			return
		}

		if err := m.MarkFinished(r.Context(), p.User.Username); err != nil {
			if !errors.Is(err, errFinishCron) {
				instanceFail(log, w, err, "finish migration")

				return
			}

			// The state is recorded; the cron jobs go out paused with the
			// next web sync.
			log.ErrorContext(r.Context(), "pause cron jobs after the migration", "err", err)
		}

		audit(r, p.User.ID, "instance.migration.finish", "")
		writeJSON(w, http.StatusOK, instanceGrantJSON{InstanceMigrationGrant: g, Frozen: true, Finished: true})
	}))

	const source = "/api/v1/migrations/instance/source"

	reply := func(w http.ResponseWriter, info agentapi.InstanceSourceInfo, err error, what string) {
		if err != nil {
			instanceFail(log, w, err, what)

			return
		}

		writeJSON(w, http.StatusOK, info)
	}

	mux.Op("GET "+source, openapi.Operation{
		ID: "getInstanceSource", Tag: "migrations", Summary: "Get the old Hostashi server to move from", Out: agentapi.InstanceSourceInfo{},
	}, a.allow("migrations:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		info, err := m.Source(r.Context())
		reply(w, info, err, "read instance source")
	}))

	mux.Op("PUT "+source, openapi.Operation{
		ID: "setInstanceSource", Tag: "migrations", Summary: "Set the old Hostashi server's address and get the migration code", In: agentapi.InstanceSourceSetRequest{}, Out: agentapi.InstanceSourceInfo{},
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in agentapi.InstanceSourceSetRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if err := in.Validate(); err != nil {
			instanceFail(log, w, err, "set instance source")

			return
		}

		info, err := m.SetSource(r.Context(), in)
		if err == nil {
			audit(r, p.User.ID, "instance.source.set", agentapi.CloudPanelSource{Host: in.Host, Port: in.Port}.Addr())
		}

		reply(w, info, err, "set instance source")
	}))

	// The host key comes from the old panel's grant, which the person
	// copies over; nothing is scanned over the network, so a man in the
	// middle cannot slip in a key here.
	mux.Op("PUT "+source+"/hostkey", openapi.Operation{
		ID: "setInstanceSourceHostKey", Tag: "migrations", Summary: "Trust the old server's host key as its panel shows it", In: hostKeyRequest{}, Out: agentapi.InstanceSourceInfo{},
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in hostKeyRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if _, err := backup.ParseHostKey(in.Key); err != nil {
			instanceFail(log, w, err, "set instance source host key")

			return
		}

		info, err := m.SetSourceHostKey(r.Context(), in.Key)
		if err == nil {
			audit(r, p.User.ID, "instance.source.hostkey", info.HostKey)
		}

		reply(w, info, err, "set instance source host key")
	}))

	mux.Op("DELETE "+source, openapi.Operation{
		ID: "deleteInstanceSource", Tag: "migrations", Summary: "Forget the old server and this server's migration key", Out: agentapi.InstanceSourceInfo{},
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		info, err := m.DeleteSource(r.Context())
		if err == nil {
			audit(r, p.User.ID, "instance.source.delete", "")
		}

		reply(w, info, err, "delete instance source")
	}))

	registerInstanceImport(mux, a, m, audit, log)
}

// registerInstanceImport adds the new server's import routes (ADR-0094).
func registerInstanceImport(mux *routeMux, a authn, m InstanceMigration, audit func(*http.Request, int64, string, string), log *slog.Logger) {
	const imp = "/api/v1/migrations/instance/import"

	status := func(w http.ResponseWriter, st InstanceImportStatus, err error, what string) {
		if err != nil {
			instanceFail(log, w, err, what)

			return
		}

		writeJSON(w, http.StatusOK, st)
	}

	mux.Op("GET "+imp, openapi.Operation{
		ID: "getInstanceImport", Tag: "migrations", Summary: "Get the import of the old server's panel state", Out: InstanceImportStatus{},
	}, a.allow("migrations:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		st, err := m.ImportStatus(r.Context())
		status(w, st, err, "read instance import")
	}))

	mux.Op("POST "+imp, openapi.Operation{
		ID: "startInstanceImport", Tag: "migrations", Summary: "Fetch the old server's panel state and seal its secrets again", Out: InstanceImportStatus{},
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		st, err := m.StartImport(r.Context(), p.User.Username)
		if err == nil {
			audit(r, p.User.ID, "instance.import.start", "")
		}

		status(w, st, err, "start instance import")
	}))

	// The entry is written before the import: the import keeps this
	// panel's own entries and puts them after the old server's log.
	mux.Op("POST "+imp+"/apply", openapi.Operation{
		ID: "applyInstanceImport", Tag: "migrations",
		Summary: "Replace this panel's state with the old server's; all sessions end",
		Out:     InstanceImportStatus{},
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		audit(r, p.User.ID, "instance.import.apply", "")

		st, err := m.ApplyImport(r.Context())
		status(w, st, err, "apply instance import")
	}))

	mux.Op("POST "+imp+"/resume", openapi.Operation{
		ID: "resumeInstanceImport", Tag: "migrations",
		Summary: "Continue the steps after the import (build the sites, copy their files) where they stopped",
		Out:     InstanceImportStatus{},
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		st, err := m.Resume(r.Context())
		if err == nil {
			audit(r, p.User.ID, "instance.import.resume", "")
		}

		status(w, st, err, "resume instance import")
	}))

	mux.Op("POST "+imp+"/final", openapi.Operation{
		ID: "startInstanceFinalSync", Tag: "migrations",
		Summary: "Copy the files and databases of some sites, or all, once more: the final sync after the old server shows their maintenance page",
		In:      instanceFinalRequest{},
		Out:     InstanceImportStatus{},
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in instanceFinalRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if len(in.Sites) > maxFinalSites {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", fmt.Sprintf("at most %d sites at once", maxFinalSites))

			return
		}

		st, err := m.StartFinal(r.Context(), in.Sites)
		if err == nil {
			audit(r, p.User.ID, "instance.import.final", strings.Join(in.Sites, ","))
		}

		status(w, st, err, "start final sync")
	}))

	registerInstanceClose(mux, a, m, audit, log)
}

// registerInstanceClose adds the close of the new server's side.
func registerInstanceClose(mux *routeMux, a authn, m InstanceMigration, audit func(*http.Request, int64, string, string), log *slog.Logger) {
	mux.Op("POST /api/v1/migrations/instance/import/close", openapi.Operation{
		ID: "closeInstanceImport", Tag: "migrations",
		Summary: "Close the migration on this server after the final sync: take the backup target over and start certificates, cron jobs and emails",
		Out:     InstanceImportStatus{},
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		st, err := m.CloseImport(r.Context())
		if err == nil {
			audit(r, p.User.ID, "instance.import.close", "")

			for _, warn := range st.Warnings {
				log.WarnContext(r.Context(), "instance migration close", "warning", warn)
			}
		}

		if err != nil {
			instanceFail(log, w, err, "close instance migration")

			return
		}

		writeJSON(w, http.StatusOK, st)
	}))
}

// maxFinalSites bounds the sites of one final sync request.
const maxFinalSites = 5000

// instanceFinalRequest names the sites of a final sync; none means all.
type instanceFinalRequest struct {
	Sites []string `json:"sites,omitempty"`
}
