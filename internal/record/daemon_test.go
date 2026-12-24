package record

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mertbahardogan/escope/internal/constants"
)

func TestShardChangesKeepEveryReplica(t *testing.T) {
	row := func(name string) map[string]any {
		return map[string]any{constants.IndexField: "orders", constants.ShardField: "1", constants.PrirepField: constants.ReplicaShortString, constants.ShardRowNodeField: name, constants.StateField: constants.ShardStateStarted}
	}
	_, baseline, _ := shardChanges([]map[string]any{row("a"), row("b")}, nil)
	reordered, _, _ := shardChanges([]map[string]any{row("b"), row("a")}, baseline)
	if !strings.Contains(reordered, "(no changes)") {
		t.Fatal(reordered)
	}
	moved, _, _ := shardChanges([]map[string]any{row("c"), row("b")}, baseline)
	if !strings.Contains(moved, "STARTED@a") || !strings.Contains(moved, "STARTED@c") {
		t.Fatal(moved)
	}
}

func TestRecorderStopsWhenItsSessionIsCleared(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	session := &Session{PID: os.Getpid(), LogPath: "test.log"}
	if err := writeSession(session); err != nil {
		t.Fatal(err)
	}
	if writeSession(session) == nil {
		t.Fatal("duplicate session replaced an active recorder")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go watchSession(ctx, cancel, session.LogPath)
	if err := StopRecording(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("sampler did not stop")
	}
}
