package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sungphan/DBVault/internal/compression"
	"github.com/sungphan/DBVault/internal/config"
	"github.com/sungphan/DBVault/internal/database"
	"github.com/sungphan/DBVault/internal/delta"
	"github.com/sungphan/DBVault/internal/encryption"
	"github.com/sungphan/DBVault/internal/fault"
	"github.com/sungphan/DBVault/internal/keymanager"
	"github.com/sungphan/DBVault/internal/metadata"
	"github.com/sungphan/DBVault/internal/notify"
	"github.com/sungphan/DBVault/internal/pipeline"
	"github.com/sungphan/DBVault/internal/retention"
	"github.com/sungphan/DBVault/internal/storage"
)

type Service struct {
	Config   config.Config
	DB       database.Adapter
	Store    storage.Provider
	Logger   *slog.Logger
	Version  string
	Now      func() time.Time
	Notifier notify.Notifier
	Observe  func(Event)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}
func (s *Service) log(message string, args ...any) {
	if s.Logger != nil {
		s.Logger.Info(message, args...)
	}
}
func (s *Service) Test(ctx context.Context) (database.Info, error) {
	if s.DB == nil {
		return database.Info{}, fault.Wrap(fault.Unsupported, "database adapter", fmt.Errorf("not implemented"))
	}
	s.stage("preflight", "start")
	info, err := s.DB.Preflight(ctx)
	if err == nil {
		s.emit(Event{Stage: "preflight", State: "complete", Info: info})
	}
	return info, err
}
func (s *Service) Backup(ctx context.Context, kind string, dry bool) (metadata.Manifest, error) {
	result, err := s.BackupWithResult(ctx, kind, dry)
	return result.Manifest, err
}

func (s *Service) BackupWithResult(ctx context.Context, kind string, dry bool) (operation BackupResult, resultErr error) {
	operation.BackupStatus = "failed"
	operation.Verification = VerificationResult{Requested: s.Config.Protection != nil && s.Config.Protection.VerifyAfterBackup, Status: "not_requested", EvidenceStatus: "not_requested"}
	notificationStart := s.now()
	defer func() {
		if !dry {
			eventManifest := operation.Manifest
			eventManifest.Duration = s.now().Sub(notificationStart).Seconds()
			s.recordOperation(ctx, "backup", notificationStart, eventManifest.Pipeline.Stored, resultErr)
			s.notifyBackup(ctx, eventManifest, resultErr, operation.BackupStatus, operation.Verification)
		}
	}()
	var m metadata.Manifest
	if s.DB == nil {
		return operation, fault.Wrap(fault.Unsupported, "database adapter", fmt.Errorf("not implemented"))
	}
	if kind != "full" && kind != "incremental" {
		return operation, fmt.Errorf("backup type must be full or incremental")
	}
	if err := database.RequireBackup(s.DB, "full"); err != nil {
		return operation, err
	}
	info, err := s.Test(ctx)
	if err != nil {
		return operation, err
	}
	var encryptionKey []byte
	var keyWrapper encryption.Wrapper
	if s.Config.Encryption != nil {
		if s.Config.Encryption.Providers[s.Config.Encryption.KeyID].Type != "" {
			keyWrapper, err = keymanager.Resolve(ctx, s.Config.Encryption, s.Config.Encryption.KeyID)
		} else {
			encryptionKey, err = encryption.Key(s.Config.Encryption.Keys[s.Config.Encryption.KeyID])
		}
		if err != nil {
			return operation, err
		}
	}
	var base metadata.Manifest
	defer clear(encryptionKey)
	var baseFile *os.File
	var current *os.File
	var deltaMetadata *metadata.Delta
	if kind == "incremental" && !dry {
		release, e := s.chainLock(ctx)
		if e != nil {
			return operation, e
		}
		defer release(&resultErr)
		base, e = s.latestBase(ctx)
		if e != nil {
			return operation, e
		}
		if base.Delta != nil && base.Delta.Depth >= 32 {
			return operation, fmt.Errorf("incremental chain limit reached; create a full backup")
		}
		s.stage("backup.base", "start")
		baseFile, e = s.materialize(ctx, base.Name, 0)
		if e != nil {
			return operation, e
		}
		defer removeTemp(baseFile)
		s.stage("backup.base", "complete")
		if !dry {
			current, e = os.CreateTemp("", "dbvault-current-*")
			if e != nil {
				return operation, e
			}
			defer removeTemp(current)
			s.stage("backup.dump", "start")
			if e = s.DB.Dump(ctx, current); e != nil {
				return operation, e
			}
			if _, e = current.Seek(0, io.SeekStart); e != nil {
				return operation, e
			}
			h, n, e := pipeline.Hash(ctx, current, io.Discard)
			if e != nil {
				return operation, fmt.Errorf("read current dump: %w", e)
			}
			if n == 0 {
				return operation, fmt.Errorf("native dump produced no data")
			}
			if _, e = current.Seek(0, io.SeekStart); e != nil {
				return operation, e
			}
			s.stage("backup.dump", "complete")
			depth := 1
			if base.Delta != nil {
				depth = base.Delta.Depth + 1
			}
			deltaMetadata = &metadata.Delta{BaseName: base.Name, BaseID: base.ID, BaseHash: base.Checksum.Hash, RawHash: h, Depth: depth}
		}
	}
	if dry && kind == "incremental" {
		base, e := s.latestBase(ctx)
		if e != nil {
			return operation, e
		}
		if base.Delta != nil && base.Delta.Depth >= 32 {
			return operation, fmt.Errorf("incremental chain limit reached; create a full backup")
		}
		bf, e := s.materialize(ctx, base.Name, 0)
		if e != nil {
			return operation, e
		}
		removeTemp(bf)
	}
	if dry {
		operation.BackupStatus = "not_created"
		return operation, nil
	}
	c, err := compression.New(s.Config.Compression.Type, s.Config.Compression.Level)
	if err != nil {
		return operation, err
	}
	start := notificationStart
	extension := s.DB.Extension() + c.Extension()
	if kind == "incremental" {
		extension = ".delta" + c.Extension()
	}
	if encryptionKey != nil || keyWrapper != nil {
		extension += ".enc"
	}
	id, key, err := metadata.Identity(s.Config.Database.Database, extension, start)
	if err != nil {
		return operation, err
	}
	complete := start
	m = metadata.Manifest{Version: "1.0", ID: id, Name: key, BackupType: kind, CreatedAt: start, CompletedAt: complete, Database: metadata.Database{Engine: s.DB.Name(), Version: info.ServerVersion, Name: s.Config.Database.Database, Format: s.DB.Format()}, Pipeline: metadata.Pipeline{Compression: s.Config.Compression.Type, Level: s.Config.Compression.Level, Raw: 0, Stored: 0}, Checksum: metadata.Checksum{Algorithm: "sha256", Hash: ""}, Duration: complete.Sub(start).Seconds(), Status: "completed", ApplicationVersion: s.Version, ToolVersion: info.ToolVersion, Storage: s.Config.Storage.Type}
	m.Delta = deltaMetadata
	if encryptionKey != nil || keyWrapper != nil {
		m.Encryption = &metadata.Encryption{Algorithm: encryption.Algorithm, KeyID: s.Config.Encryption.KeyID}
		if keyWrapper != nil {
			m.Encryption.Algorithm = encryption.ManagedAlgorithm
		}
	}
	m.Database.IncludeTables = append([]string(nil), s.Config.Database.Options.IncludeTables...)
	m.Database.ExcludeTables = append([]string(nil), s.Config.Database.Options.ExcludeTables...)
	m.Database.IncludeCollections = append([]string(nil), s.Config.Database.Options.IncludeCollections...)
	m.Database.ExcludeCollections = append([]string(nil), s.Config.Database.Options.ExcludeCollections...)
	s.log("backup started", "backup_id", id, "operation", "backup", "database_type", s.DB.Name(), "database_name", s.Config.Database.Database, "storage", s.Config.Storage.Type, "compression", s.Config.Compression.Type)
	s.stage("backup.stream", "start")
	pipeR, pipeW := io.Pipe()
	defer pipeR.Close()
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	var digest string
	var stored, raw int64
	done := make(chan error, 1)
	go func() {
		// The checksum writer sits after compression; native output is counted first.
		h := newHashWriter(pipeW)
		var destination io.Writer = h
		var encrypted *encryption.Writer
		var e error
		if keyWrapper != nil {
			encrypted, e = encryption.NewManagedWriter(child, h, keyWrapper, encryptionContext(m))
			destination = encrypted
		} else if encryptionKey != nil {
			encrypted, e = encryption.NewWriter(h, encryptionKey, encryptionContext(m))
			destination = encrypted
		}
		var cw io.WriteCloser
		if e == nil {
			cw, e = c.Compress(destination)
		}
		if e == nil {
			count := &pipeline.Counter{Writer: cw}
			if current != nil {
				raw, e = delta.Encode(count, pipeline.Reader{Context: child, Source: current}, baseFile)
			} else {
				e = s.DB.Dump(child, count)
				raw = count.N
			}
			closeErr := cw.Close()
			if e == nil {
				e = closeErr
			}
		}
		if e == nil && encrypted != nil {
			e = encrypted.Close()
		}
		digest = h.digest()
		stored = h.N
		if e == nil && raw == 0 {
			e = fmt.Errorf("native dump produced no data")
		}
		pipeW.CloseWithError(e)
		done <- e
	}()
	err = s.Store.Put(child, key, s.meter(pipeR, "backup.stream", 0), -1)
	storedSuccessfully := err == nil
	if err != nil {
		cancel()
		pipeR.CloseWithError(err)
	}
	producerErr := <-done
	if err == nil {
		err = producerErr
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		if storedSuccessfully {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cleanupCancel()
			err = errors.Join(err, s.Store.Delete(cleanupCtx, key))
		}
		return operation, fault.Wrap(fault.Backup, "stream dump", err)

	}
	s.stage("backup.stream", "complete")
	complete = s.now()
	m.CompletedAt = complete
	m.Duration = complete.Sub(start).Seconds()
	m.Pipeline.Raw = raw
	m.Pipeline.Stored = stored
	m.Checksum.Hash = digest
	m.RowCounts = s.sourceRowCounts(ctx)
	s.stage("backup.register", "start")
	b, err := metadata.Encode(m)
	if errors.Is(err, metadata.ErrManifestTooLarge) && m.RowCounts != nil {
		s.log("row counts not recorded", "operation", "backup", "error", err.Error())
		m.RowCounts = nil
		b, err = metadata.Encode(m)
	}
	if err == nil {
		err = storage.PublishManifest(ctx, s.Store, key+".meta.json", b)
	}
	if err != nil {
		return operation, fault.Wrap(fault.Storage, "register manifest", err)
	}
	operation.Manifest = m
	operation.BackupID = m.ID
	operation.BackupStatus = "success"
	s.emit(Event{Stage: "backup.register", State: "complete", Manifest: m})
	s.log("backup completed", "backup_id", id, "status", "completed", "duration", m.Duration, "size", stored)
	if operation.Verification.Requested {
		verifiedManifest, verification, verifyErr := s.verifyAndRecord(ctx, key, &m)
		operation.Manifest = verifiedManifest
		operation.Verification = verification
		if verifyErr != nil {
			wrapped := &PostBackupVerificationError{Verification: verification, Err: verifyErr}
			s.log("backup created but post-backup verification failed", "backup_id", m.ID, "verification_status", verification.Status, "failure_category", verification.FailureCategory)
			return operation, wrapped
		}
		s.log("backup post-verification completed", "backup_id", m.ID, "verification_status", verification.Status, "verified_bytes", verification.Bytes)
	}
	return operation, nil
}
func (s *Service) ReadManifest(ctx context.Context, key string) (metadata.Manifest, error) {
	r, err := s.Store.Get(ctx, key+".meta.json")
	if err != nil {
		return metadata.Manifest{}, fault.Wrap(fault.Integrity, "open manifest", err)
	}
	defer r.Close()
	m, err := metadata.Decode(r)
	if err == nil && m.Name != key {
		err = fmt.Errorf("manifest backup_name does not match target")
	}
	return m, fault.Wrap(fault.Integrity, "validate manifest", err)
}

func boundedArtifact(r io.Reader, size int64) io.Reader {
	if size < math.MaxInt64 {
		size++
	}
	return io.LimitReader(r, size)
}

// snapshot verifies the exact stored bytes into an operator-private temporary
// file. Restore never reopens a mutable source after verification.
func (s *Service) snapshot(ctx context.Context, key string) (metadata.Manifest, *os.File, error) {
	s.stage("manifest", "start")
	m, err := s.ReadManifest(ctx, key)
	if err != nil {
		return m, nil, err
	}
	s.emit(Event{Stage: "manifest", State: "complete", Manifest: m})
	r, err := s.Store.Get(ctx, key)
	if err != nil {
		return m, nil, fault.Wrap(fault.Integrity, "open artifact", err)
	}
	defer r.Close()
	f, err := os.CreateTemp("", "dbvault-verified-*")
	if err != nil {
		return m, nil, err
	}
	fail := func(e error) (metadata.Manifest, *os.File, error) {
		f.Close()
		os.Remove(f.Name())
		return m, nil, fault.Wrap(fault.Integrity, "verify stored artifact", e)
	}
	s.stage("restore.verify", "start")
	digest, n, err := pipeline.Hash(ctx, s.meter(boundedArtifact(r, m.Pipeline.Stored), "restore.verify", m.Pipeline.Stored), f)
	if err != nil {
		return fail(err)
	}
	if digest != m.Checksum.Hash || n != m.Pipeline.Stored {
		return fail(fmt.Errorf("checksum or stored size mismatch; restore aborted"))
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return fail(err)
	}
	s.stage("restore.verify", "complete")
	return m, f, nil
}
func (s *Service) Restore(ctx context.Context, key string, confirm, dry bool, o database.RestoreOptions) (resultErr error) {
	return s.restore(ctx, key, confirm, dry, o, nil, nil)
}

// prepare is reserved for the recovery drill's exclusively owned target. It
// runs only after the same immutable snapshot has passed stored-byte verification.
func (s *Service) restore(ctx context.Context, key string, confirm, dry bool, o database.RestoreOptions, prepare func(context.Context, metadata.Manifest) error, beforeWrite func() error) (resultErr error) {
	var notificationManifest metadata.Manifest
	notificationStart := s.now()
	defer func() {
		if !dry {
			notificationManifest.Duration = s.now().Sub(notificationStart).Seconds()
			s.notify(ctx, "restore", notificationManifest, resultErr)
		}
	}()
	if !confirm && !dry {
		return fault.Wrap(fault.Restore, "confirmation", fmt.Errorf("must specify --confirm for destructive restore"))
	}
	if s.DB == nil {
		return fault.Wrap(fault.Unsupported, "database adapter", fmt.Errorf("not implemented"))
	}
	if (len(o.Tables) > 0 || len(o.Schemas) > 0 || len(o.Collections) > 0) && !s.DB.Capabilities().SelectiveRestore {
		return fault.Wrap(fault.Unsupported, "selective restore", fmt.Errorf("not supported by the configured adapter"))
	}
	m, f, err := s.snapshot(ctx, key)
	if err != nil {
		return err
	}
	notificationManifest = m
	defer func() { f.Close(); os.Remove(f.Name()) }()
	if m.Database.Engine != s.DB.Name() || m.Database.Format != s.DB.Format() {
		return fault.Wrap(fault.Unsupported, "restore compatibility", fmt.Errorf("backup engine or format differs from configured adapter"))
	}
	payload, err := s.materializeSnapshot(ctx, m, f, 0)
	if err != nil {
		return err
	}
	defer removeTemp(payload)
	if prepare != nil {
		if err := prepare(ctx, m); err != nil {
			return err
		}
	}
	info, err := s.Test(ctx)
	if err != nil {
		return err
	}
	if err = s.DB.Compatible(info, m.Database.Version, m.ToolVersion); err != nil {
		return fault.Wrap(fault.Unsupported, "restore compatibility", err)
	}
	s.stage("restore.compatibility", "complete")
	if dry {
		return nil
	}
	if beforeWrite != nil {
		if err := beforeWrite(); err != nil {
			return err
		}
	}
	r := pipeline.Reader{Context: ctx, Source: payload}
	// Feed a pipe so all decompression errors and trailer checks propagate even
	// when a native process exits early. Cancel and close both ends on failure.
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	pr, pw := io.Pipe()
	defer pr.Close()
	done := make(chan error, 1)
	go func() {
		n, e := io.Copy(pw, pipeline.Reader{Context: child, Source: r})
		if e == nil && n != m.Pipeline.Raw {
			e = fmt.Errorf("uncompressed size mismatch")
		}
		pw.CloseWithError(e)
		done <- e
	}()
	o.SourceDatabase = m.Database.Name
	s.stage("restore.write", "start")
	err = s.DB.Restore(child, s.meter(pr, "restore.write", m.Pipeline.Raw), o)
	cancel()
	pr.CloseWithError(fmt.Errorf("restore process finished"))
	copyErr := <-done
	// Cancellation used to stop the producer after a native restore failure is
	// internal teardown, not evidence that the operator cancelled the drill.
	if err != nil && ctx.Err() == nil && errors.Is(copyErr, context.Canceled) {
		copyErr = nil
	}
	if err != nil || copyErr != nil {
		return fault.Wrap(fault.Restore, "native restore", errors.Join(err, copyErr))
	}
	s.stage("restore.write", "complete")
	s.log("restore completed", "backup_id", m.ID, "operation", "restore", "status", "completed")
	return nil
}

func (s *Service) notify(ctx context.Context, operation string, m metadata.Manifest, err error) {
	if s.Notifier == nil {
		return
	}
	status := "completed"
	message := ""
	if err != nil {
		status = "failed"
		message = err.Error()
	}
	event := notify.Event{Operation: operation, Status: status, BackupID: m.ID, DatabaseType: s.Config.Database.Type, DatabaseName: s.Config.Database.Database, Size: m.Pipeline.Stored, Duration: m.Duration, Error: message}
	nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if e := s.Notifier.Send(nctx, event); e != nil && s.Logger != nil {
		s.Logger.Warn("notification failed", "operation", operation, "error_category", "notification", "error", e)
	}
}

func (s *Service) notifyBackup(ctx context.Context, m metadata.Manifest, err error, backupStatus string, verification VerificationResult) {
	if s.Notifier == nil {
		return
	}
	status := "completed"
	message := ""
	if err != nil {
		status = "failed"
		message = err.Error()
	}
	var postVerification *PostBackupVerificationError
	if errors.As(err, &postVerification) {
		message = "stored-artifact verification " + postVerification.Verification.Status + " (" + postVerification.Verification.FailureCategory + ")"
	}
	event := notify.Event{Operation: "backup", Status: status, BackupStatus: backupStatus, VerificationRequested: verification.Requested, VerificationStatus: verification.Status, VerificationEvidenceStatus: verification.EvidenceStatus, BackupID: m.ID, DatabaseType: s.Config.Database.Type, DatabaseName: s.Config.Database.Database, Size: m.Pipeline.Stored, Duration: m.Duration, Error: message}
	nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if e := s.Notifier.Send(nctx, event); e != nil && s.Logger != nil {
		s.Logger.Warn("notification failed", "operation", "backup", "error_category", "notification", "error", e)
	}
}
func (s *Service) List(ctx context.Context, prefix string) ([]metadata.Manifest, error) {
	return s.list(ctx, prefix, false)
}

func (s *Service) list(ctx context.Context, prefix string, includeMissing bool) ([]metadata.Manifest, error) {
	const maxParallelManifestReads = 8
	objects, err := s.Store.List(ctx, prefix)
	if err != nil {
		return nil, err
	}
	type catalogEntry struct {
		key      string
		manifest metadata.Manifest
		err      error
	}
	entries := make([]catalogEntry, 0, len(objects))
	for _, o := range objects {
		if !strings.HasSuffix(o.Key, ".meta.json") {
			continue
		}
		entries = append(entries, catalogEntry{key: strings.TrimSuffix(o.Key, ".meta.json")})
	}
	var artifactEntries map[string]bool
	if !includeMissing {
		artifactEntries = make(map[string]bool, len(entries))
		for _, entry := range entries {
			artifactEntries[entry.key] = false
		}
		for _, o := range objects {
			if _, ok := artifactEntries[o.Key]; ok {
				artifactEntries[o.Key] = true
			}
		}
	}
	result := make([]metadata.Manifest, 0, len(entries))
	for start := 0; start < len(entries); start += maxParallelManifestReads {
		end := min(start+maxParallelManifestReads, len(entries))
		var wg sync.WaitGroup
		for i := start; i < end; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				entries[i].manifest, entries[i].err = s.ReadManifest(ctx, entries[i].key)
			}(i)
		}
		wg.Wait()
		for i := start; i < end; i++ {
			entry := &entries[i]
			if entry.err != nil {
				return nil, entry.err
			}
			if includeMissing {
				result = append(result, entry.manifest)
			} else if artifactEntries[entry.key] {
				result = append(result, entry.manifest)
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].Name < result[j].Name
		}
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	return result, nil
}
func (s *Service) Delete(ctx context.Context, key string, confirm, dry bool) (resultErr error) {
	if !confirm && !dry {
		return fmt.Errorf("must specify --confirm for deletion")
	}
	if !dry {
		if err := s.Config.Storage.CheckDelete(); err != nil {
			return err
		}
	}
	if !dry {
		release, err := s.chainLock(ctx)
		if err != nil {
			return err
		}
		defer release(&resultErr)
		pending, err := storage.DeletePending(ctx, s.Store, key, ".meta.json")
		if err != nil {
			return err
		}
		if pending {
			registered, err := s.Store.Exists(ctx, key+".meta.json")
			if err != nil {
				return err
			}
			if !registered {
				return storage.DeleteRegistered(ctx, s.Store, key, ".meta.json")
			}
		}
	}
	s.stage("manifest", "start")
	m, err := s.ReadManifest(ctx, key)
	if err != nil {
		return err
	}
	s.emit(Event{Stage: "manifest", State: "complete", Manifest: m})
	items, err := s.list(ctx, "", true)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Delta != nil && item.Delta.BaseName == key {
			return fmt.Errorf("backup is required by incremental child %s", item.Name)
		}
	}
	if dry {
		s.stage("delete.preview", "complete")
		return nil
	}
	// Unregister before removing bytes; an interrupted delete cannot expose a
	// manifest pointing to missing data as a valid backup.
	s.stage("delete", "start")
	err = storage.DeleteRegistered(ctx, s.Store, key, ".meta.json")
	if err == nil {
		s.stage("delete", "complete")
	}
	return err
}

func (s *Service) Cleanup(ctx context.Context, now time.Time, dry bool) (_ []metadata.Manifest, resultErr error) {
	var pending []string
	if !dry {
		if err := s.Config.Storage.CheckDelete(); err != nil {
			return nil, err
		}
		release, err := s.chainLock(ctx)
		if err != nil {
			return nil, err
		}
		defer release(&resultErr)
		pending, err = storage.ResumeUnregisteredDeletes(ctx, s.Store, ".meta.json")
		if err != nil {
			return nil, err
		}
	}
	s.stage("cleanup.select", "start")
	// Registered entries with missing archives still count as dependencies.
	items, err := s.list(ctx, "", true)
	if err != nil {
		return nil, err
	}
	candidates, err := retention.Select(items, s.Config.Retention, now)
	if err != nil {
		return nil, err
	}
	s.stage("cleanup.select", "complete")
	if dry || (len(candidates) == 0 && len(pending) == 0) {
		return candidates, nil
	}
	s.stage("cleanup.verify", "start")
	quiet := *s
	quiet.Observe = nil
	expired := make(map[string]bool, len(candidates))
	for _, m := range candidates {
		expired[m.Name] = true
	}
	if len(candidates) > 0 {
		if err := quiet.verifyCatalog(ctx, items, expired); err != nil {
			return nil, err
		}
	}
	for _, key := range pending {
		if expired[key] {
			continue
		}
		if len(candidates) == 0 {
			if err := quiet.VerifyChain(ctx, key); err != nil {
				return nil, fmt.Errorf("resolve pending deletion for %s: %w", key, err)
			}
		}
		if err := storage.ClearPendingDelete(ctx, s.Store, key, ".meta.json"); err != nil {
			return nil, fmt.Errorf("clear pending deletion for %s: %w", key, err)
		}
	}
	s.stage("cleanup.verify", "complete")
	s.stage("cleanup.delete", "start")
	for _, m := range candidates {
		if err := storage.DeleteRegistered(ctx, s.Store, m.Name, ".meta.json"); err != nil {
			return nil, err
		}
	}
	s.stage("cleanup.delete", "complete")
	return candidates, nil
}

func (s *Service) ResumeDeletes(ctx context.Context) (resultErr error) {
	if err := s.Config.Storage.CheckDelete(); err != nil {
		return err
	}
	release, err := s.chainLock(ctx)
	if err != nil {
		return err
	}
	defer release(&resultErr)
	return storage.ResumeDeletes(ctx, s.Store, ".meta.json")
}

// sourceRowCounts records per-table counts for later drill comparison when
// protection.record_row_counts is enabled. Selective backups are skipped, since
// whole-database counts would not describe the archive. A counting failure
// leaves the already-stored backup without counts and is logged, not fatal.
func (s *Service) sourceRowCounts(ctx context.Context) *metadata.RowCounts {
	if s.Config.Protection == nil || !s.Config.Protection.RecordRowCounts {
		return nil
	}
	o := s.Config.Database.Options
	if len(o.IncludeTables)+len(o.ExcludeTables)+len(o.IncludeCollections)+len(o.ExcludeCollections) > 0 {
		s.log("row counts not recorded for a selective backup", "operation", "backup")
		return nil
	}
	counter, ok := s.DB.(database.RowCounter)
	if !ok {
		return nil
	}
	// Reserve time for manifest publication after this optional operation.
	now := time.Now()
	countDeadline := now.Add(30 * time.Second)
	if deadline, ok := ctx.Deadline(); ok && deadline.Add(-10*time.Second).Before(countDeadline) {
		countDeadline = deadline.Add(-10 * time.Second)
	}
	if !countDeadline.After(now) {
		s.log("row counts not recorded", "operation", "backup", "error", "insufficient time before backup deadline")
		return nil
	}
	countCtx, cancel := context.WithDeadline(ctx, countDeadline)
	defer cancel()
	counts, err := counter.CountRows(countCtx)
	if err != nil {
		s.log("row counts not recorded", "operation", "backup", "error", err.Error())
		return nil
	}
	// Counts are read after the dump in a separate session. Even MongoDB's
	// quiesced-write contract covers only the dump itself, so differences are
	// warnings, including tables created after the dump.
	return &metadata.RowCounts{Consistency: "separate_transaction", CountedAt: s.now().UTC(), Tables: counts}
}
