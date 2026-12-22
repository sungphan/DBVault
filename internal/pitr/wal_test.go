package pitr

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sungphan/DBVault/internal/config"
	runner "github.com/sungphan/DBVault/internal/exec"
	"github.com/sungphan/DBVault/internal/storage/local"
)

// walRunner archives the switched segment only after psql returned, as
// PostgreSQL does.
type walRunner struct {
	version, boundary, dir string
}

func (r *walRunner) LookPath(name string) (string, error) { return name, nil }
func (r *walRunner) Run(_ context.Context, spec runner.Spec) error {
	args := strings.Join(spec.Args, " ")
	out := ""
	switch {
	case strings.Contains(args, "--version"):
		out = "psql (PostgreSQL) 17.0"
	case strings.Contains(args, "pg_control_system"):
		out = "source|" + r.version
	case strings.Contains(args, "clock_timestamp"):
		out = time.Now().UTC().Format(time.RFC3339Nano)
	case strings.Contains(args, "pg_switch_wal"):
		if strings.Contains(args, "pg_switch_wal() - 1") != (r.version >= "170000") {
			return fmt.Errorf("wrong boundary query for %s: %s", r.version, args)
		}
		out = r.boundary
		path := filepath.Join(r.dir, r.boundary)
		time.AfterFunc(150*time.Millisecond, func() {
			os.WriteFile(path, make([]byte, 100), 0600)
			time.Sleep(150 * time.Millisecond)
			os.WriteFile(path, make([]byte, 1<<20), 0600)
		})
	default:
		return fmt.Errorf("unexpected native command %s", args)
	}
	_, err := io.WriteString(spec.Stdout, out)
	return err
}

func TestPostgresCaptureWaitsForArchive(t *testing.T) {
	for _, version := range []string{"160004", "170002"} {
		store, err := local.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		dir := t.TempDir()
		segment := func(n int) string { return fmt.Sprintf("00000001%016X", n) }
		if err := os.WriteFile(filepath.Join(dir, segment(2)), make([]byte, 1<<20), 0600); err != nil {
			t.Fatal(err)
		}
		fake := &walRunner{version: version, boundary: segment(3), dir: dir}
		svc := Service{Store: store, Runner: fake, Config: config.Config{Database: config.Database{Type: "postgres"}, PITR: &config.PITR{ArchiveDirectory: dir}}}
		at := time.Now().Add(-time.Minute).UTC()
		base := Record{Name: "pitr_" + strings.Repeat("a", 32) + ".tar", Engine: "postgres", Identity: "source", ServerVersion: version, Kind: "base", Start: segment(2), End: segment(2), SegmentSize: 1 << 20, From: at, Until: at, Hash: strings.Repeat("0", 64)}
		got, err := svc.captureFrom(context.Background(), base, 1)
		if err != nil || got.Start != segment(2) || got.End != segment(4) {
			t.Fatal(version, got, err)
		}
		if _, err = svc.captureFrom(context.Background(), got, 2); err == nil || !strings.Contains(err.Error(), "no new WAL") {
			t.Fatal(version, err)
		}
	}
	if err := waitArchived(context.Background(), filepath.Join(t.TempDir(), "missing"), 1, time.Millisecond); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatal(err)
	}
}
