package ragops

import (
	"context"
	"testing"
	"time"
)

func TestReindexJobStaleIsReclaimed(t *testing.T) {
	svc := NewService(nil)
	ctx := context.Background()
	old := &ReindexJobView{
		ID: "stale-job", KBID: "1", Status: "running", Total: 3,
		StartedAt: time.Now().Add(-2 * maintenanceReindexJobTimeout).UTC().Format(time.RFC3339),
	}
	if err := svc.putReindexJob(ctx, old); err != nil {
		t.Fatalf("putReindexJob: %v", err)
	}
	got, err := svc.ReindexJobStatus(ctx, old.ID)
	if err != nil {
		t.Fatalf("ReindexJobStatus: %v", err)
	}
	if got.Status != "failed" || got.Error != "job interrupted or timed out" || got.FinishedAt == "" {
		t.Fatalf("stale job 未回收: %+v", got)
	}
}

func TestReindexJobFreshStaysRunning(t *testing.T) {
	svc := NewService(nil)
	ctx := context.Background()
	fresh := &ReindexJobView{
		ID: "fresh-job", KBID: "1", Status: "running", Total: 3,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := svc.putReindexJob(ctx, fresh); err != nil {
		t.Fatalf("putReindexJob: %v", err)
	}
	got, err := svc.ReindexJobStatus(ctx, fresh.ID)
	if err != nil {
		t.Fatalf("ReindexJobStatus: %v", err)
	}
	if got.Status != "running" {
		t.Fatalf("新任务不应被回收: %+v", got)
	}
}
