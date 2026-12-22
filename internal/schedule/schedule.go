// Package schedule supplies durable cron definitions and a foreground daemon.
package schedule

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/robfig/cron/v3"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"
)

type Job struct {
	BaseEvery         string `json:"base_every,omitempty"`
	Cleanup           bool   `json:"cleanup,omitempty"`
	Operation         string `json:"operation,omitempty"`
	BackupType        string `json:"backup_type,omitempty"`
	RecoveryDirectory string `json:"recovery_directory,omitempty"`
	ID                string `json:"id"`
	Cron              string `json:"cron"`
	Config            string `json:"config"`
	Enabled           bool   `json:"enabled"`
	Timeout           string `json:"timeout,omitempty"`
}
type State struct {
	Version int   `json:"version"`
	Jobs    []Job `json:"jobs"`
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var parser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

func Validate(j Job) error {
	if j.Operation != "" && j.Operation != "backup" && j.Operation != "recovery" && j.Operation != "pitr" {
		return fmt.Errorf("schedule operation must be backup, recovery or pitr")
	}
	if j.BaseEvery != "" {
		d, err := time.ParseDuration(j.BaseEvery)
		if err != nil || d < 0 || j.Operation != "pitr" {
			return fmt.Errorf("base-every requires pitr and a nonnegative duration")
		}
	}
	if j.Timeout != "" {
		if d, err := time.ParseDuration(j.Timeout); err != nil || d <= 0 {
			return fmt.Errorf("schedule timeout must be a positive duration such as 6h")
		}
	}
	if j.Cleanup && j.Operation != "pitr" {
		return fmt.Errorf("scheduled cleanup requires pitr")
	}
	if j.Operation != "recovery" && j.RecoveryDirectory != "" {
		return fmt.Errorf("recovery directory requires a recovery schedule")
	}
	if j.BackupType != "" && j.BackupType != "full" && j.BackupType != "incremental" {
		return fmt.Errorf("schedule backup type must be full or incremental")
	}
	if j.Operation == "recovery" && j.BackupType != "" {
		return fmt.Errorf("recovery schedule cannot specify a backup type")
	}
	if !identifier.MatchString(j.ID) {
		return fmt.Errorf("schedule ID must contain 1-64 letters, digits, underscores or hyphens")
	}
	// robfig/cron slices at the first space when parsing a timezone.
	if (strings.HasPrefix(j.Cron, "TZ=") || strings.HasPrefix(j.Cron, "CRON_TZ=")) && !strings.Contains(j.Cron, " ") {
		return fmt.Errorf("timezone must be followed by a five-field cron expression")
	}
	if _, err := parser.Parse(j.Cron); err != nil {
		return fmt.Errorf("invalid five-field cron expression: %w", err)
	}
	if j.Config == "" {
		return fmt.Errorf("schedule requires a config file")
	}
	return nil
}
func Load(path string) (State, error) {
	s := State{Version: 1, Jobs: []Job{}}
	f, e := os.Open(path)
	if os.IsNotExist(e) {
		return s, nil
	}
	if e != nil {
		return s, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return s, e
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return s, fmt.Errorf("schedule state must be a regular file under 1 MiB")
	}
	d := json.NewDecoder(io.LimitReader(f, 1<<20))
	d.DisallowUnknownFields()
	if e = d.Decode(&s); e != nil {
		return s, e
	}
	var extra any
	if e = d.Decode(&extra); e != io.EOF {
		return s, fmt.Errorf("schedule state has trailing data")
	}
	if s.Version != 1 {
		return s, fmt.Errorf("unsupported schedule state version")
	}
	seen := map[string]bool{}
	for _, j := range s.Jobs {
		if e = Validate(j); e != nil {
			return s, e
		}
		if seen[j.ID] {
			return s, fmt.Errorf("duplicate schedule ID")
		}
		seen[j.ID] = true
	}
	return s, nil
}

// Update serializes writers using an exclusive, operator-owned lock file. A
// crashed writer may leave this lock; it must be removed after checking no
// writer is running. Definitions never store resolved credentials.
func Update(path string, change func(*State) error) error {
	abs, e := filepath.Abs(path)
	if e != nil {
		return e
	}
	lock, e := os.OpenFile(abs+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return fmt.Errorf("schedule state is locked or unavailable: %w", e)
	}
	lock.Close()
	defer os.Remove(abs + ".lock")
	s, e := Load(abs)
	if e != nil {
		return e
	}
	if e = change(&s); e != nil {
		return e
	}
	seen := map[string]bool{}
	for _, j := range s.Jobs {
		if e = Validate(j); e != nil {
			return e
		}
		if seen[j.ID] {
			return fmt.Errorf("duplicate schedule ID")
		}
		seen[j.ID] = true
	}
	b, e := json.MarshalIndent(s, "", "  ")
	if e != nil {
		return e
	}
	if len(b) > 1<<20 {
		return fmt.Errorf("schedule state exceeds 1 MiB")
	}
	f, e := os.CreateTemp(filepath.Dir(abs), ".dbvault-schedule-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, e = f.Write(b); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), abs)
}

type Result struct {
	ID      string
	Err     error
	Skipped bool
}

// Run uses UTC unless a job explicitly supplies CRON_TZ. It never catches up
// missed executions. One job runs at a time; others wait their turn. A job is
// skipped only while its own previous run is still waiting or running.
func Run(ctx context.Context, jobs []Job, run func(context.Context, Job) error, report func(Result)) error {
	engine := cron.New(cron.WithParser(parser), cron.WithLocation(time.UTC))
	var turn sync.Mutex
	for _, job := range jobs {
		j := job
		if e := Validate(j); e != nil {
			return e
		}
		if !j.Enabled {
			continue
		}
		var active sync.Mutex
		if _, e := engine.AddFunc(j.Cron, func() {
			if ctx.Err() != nil {
				return
			}
			if !active.TryLock() {
				if report != nil {
					report(Result{ID: j.ID, Skipped: true})
				}
				return
			}
			defer active.Unlock()
			turn.Lock()
			defer turn.Unlock()
			if ctx.Err() != nil {
				return
			}
			e := run(ctx, j)
			if report != nil {
				report(Result{ID: j.ID, Err: e})
			}
		}); e != nil {
			return e
		}
	}
	engine.Start()
	<-ctx.Done()
	<-engine.Stop().Done()
	return ctx.Err()
}
