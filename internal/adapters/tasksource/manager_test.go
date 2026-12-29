package tasksource

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
)

type delayedProvider struct {
	Provider
	started chan struct{}
	release chan struct{}
}

func (p *delayedProvider) Kind() core.TaskSourceKind { return core.TaskSourceGitHub }
func (p *delayedProvider) Sync(_ context.Context, cfg core.TaskSourceConfig, _ SyncCursor) (workspace.SyncPayload, error) {
	// 即使远端客户端没有及时响应取消，返回的旧批次也不能重新创建工作区。
	close(p.started)
	<-p.release
	return workspace.SyncPayload{Workspace: workspace.SyncWorkspaceMeta{ID: cfg.WorkspaceID()}}, nil
}

func TestDeleteWhileSyncing(t *testing.T) {
	ws := workspace.NewRegistry(nil)
	defer ws.Close()
	p := &delayedProvider{started: make(chan struct{}), release: make(chan struct{})}
	src := core.TaskSourceConfig{ID: "test", Name: "test", Kind: p.Kind()}
	m := NewManager(ManagerOptions{Sources: []core.TaskSourceConfig{src}, Workspaces: ws, Providers: []Provider{p}})
	done := make(chan error, 1)
	go func() {
		_, err := m.SyncOne(t.Context(), src.ID, false)
		done <- err
	}()
	select {
	case <-p.started:
	case <-time.After(3 * time.Second):
		close(p.release)
		t.Fatal("provider never started")
	}
	err := m.Delete(src.ID)
	close(p.release)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrSourceNotFound) {
		t.Fatalf("late sync: %v", err)
	}
	if len(ws.List()) != 0 || len(m.List()) != 0 {
		t.Fatal("deleted source was restored")
	}
}
