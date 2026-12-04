package jobs

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The engine keeps finished jobs only for the retention window; open jobs
// are never purged however old they are.
func TestPurgeFinishedJobs(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	old := newJob(t, s, "old-cancelled")
	if _, err := s.CancelJob(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	recent := newJob(t, s, "recent-cancelled")
	if _, err := s.CancelJob(ctx, recent.ID); err != nil {
		t.Fatal(err)
	}
	open := newJob(t, s, "old-but-open")
	// Age two of them by eight days.
	if _, err := s.pool.Exec(ctx, `UPDATE jobs SET finished_at = now() - interval '8 days', created_at = now() - interval '8 days'
		WHERE id = $1`, old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE jobs SET created_at = now() - interval '8 days' WHERE id = $1`, open.ID); err != nil {
		t.Fatal(err)
	}

	n, err := s.Purge(ctx, time.Now().Add(-7*24*time.Hour), 1)
	if err != nil || n != 1 {
		t.Fatalf("purged %d (%v), want 1", n, err)
	}
	if _, err := s.Get(ctx, old.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("old finished job still there: %v", err)
	}
	if hist, _ := s.History(ctx, old.ID); len(hist) != 0 {
		t.Errorf("its timeline should go with it, %d entries left", len(hist))
	}
	for _, keep := range []Job{recent, open} {
		if _, err := s.Get(ctx, keep.ID); err != nil {
			t.Errorf("job %s should be kept: %v", keep.ID, err)
		}
	}
}
