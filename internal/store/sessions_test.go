package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "deck.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCardSettingsAndKnowledge(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if err := s.UpsertCardMirror(ctx, CardMirror{Key: "DEMO-1", Summary: "Sum"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.GetCard(ctx, "DEMO-1"); !c.Isolate {
		t.Fatal("isolate should default to on")
	}
	cs := CardSettings{AccountID: "main", WorkspaceID: "api", BaseBranch: "master", Branch: "feature/DEMO-1-x", Repos: []string{"platforms/a"}, ExtraInfo: "x"}
	if err := s.SaveCardSettings(ctx, "DEMO-1", cs); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertCardMirror(ctx, CardMirror{Key: "DEMO-1", Summary: "Sum 2"}); err != nil {
		t.Fatal(err)
	}
	c, err := s.GetCard(ctx, "DEMO-1")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Settings(); !reflect.DeepEqual(got, cs) || c.Summary != "Sum 2" {
		t.Fatalf("settings = %+v, summary %q", got, c.Summary)
	}
	if err := s.SaveCardSettings(ctx, "DEMO-2", CardSettings{}); err != nil {
		t.Fatalf("settings for an unmirrored card: %v", err)
	}

	f1, err := s.PutKnowledgeFile(ctx, "DEMO-1", "a.pdf", "/ws/tasks/DEMO-1/context/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	f2, _ := s.PutKnowledgeFile(ctx, "DEMO-1", "a.pdf", "/ws/tasks/DEMO-1/context/a.pdf")
	if f1.ID != f2.ID {
		t.Fatal("same path inserted twice")
	}
	s.ReplaceLinks(ctx, "DEMO-1", []Link{{Label: "a", URL: "u1"}, {URL: "u2"}})
	s.ReplaceLinks(ctx, "DEMO-1", []Link{{URL: "u3"}})
	ks, _ := s.ListKnowledge(ctx, "DEMO-1")
	if len(ks) != 2 || ks[0].Kind != "file" || ks[1].PathOrURL != "u3" {
		t.Fatalf("knowledge = %+v", ks)
	}
	s.DeleteKnowledge(ctx, f1.ID)
	if _, err := s.GetKnowledge(ctx, f1.ID); err != ErrNotFound {
		t.Fatalf("get deleted = %v", err)
	}
}

func TestSessions(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	s.UpsertCardMirror(ctx, CardMirror{Key: "DEMO-1", Summary: "One"})
	s.UpsertCardMirror(ctx, CardMirror{Key: "DEMO-2", Summary: "Two"})
	ins := func(id, key, started string) {
		if err := s.InsertSession(ctx, Session{ID: id, CardKey: key, Status: "starting", StartedAt: started}); err != nil {
			t.Fatal(err)
		}
	}
	ins("a", "DEMO-1", "2026-01-01T00:00:00Z")
	ins("b", "DEMO-1", "2026-01-02T00:00:00Z")
	ins("c", "DEMO-2", "2026-01-03T00:00:00Z")

	list, _ := s.ListSessions(ctx)
	if len(list) != 3 || list[0].ID != "c" || list[0].Summary != "Two" {
		t.Fatalf("list = %+v", list)
	}
	latest, _ := s.LatestSessions(ctx)
	if latest["DEMO-1"].ID != "b" || latest["DEMO-2"].ID != "c" {
		t.Fatalf("latest = %+v", latest)
	}

	if err := s.MarkResumed(ctx, "a", "deck-DEMO-1", ""); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.LatestSession(ctx, "DEMO-1"); l.ID != "a" || l.ResumedFrom != "a" || l.Status != "starting" {
		t.Fatalf("latest after resume = %+v", l)
	}
	if err := s.CloseCardSessions(ctx, "DEMO-1"); err != nil {
		t.Fatal(err)
	}
	open, _ := s.OpenSessions(ctx)
	if len(open) != 1 || open[0].ID != "c" {
		t.Fatalf("open = %+v", open)
	}
	s.SetSessionStatus(ctx, "c", "waiting", "Your turn")
	got, _ := s.GetSession(ctx, "c")
	if got.Status != "waiting" || got.Detail != "Your turn" || got.EndedAt != "" {
		t.Fatalf("got %+v", got)
	}
	s.SetSessionStatus(ctx, "c", "done", "")
	if got, _ := s.GetSession(ctx, "c"); got.EndedAt == "" {
		t.Fatal("done without ended_at")
	}
	if _, err := s.GetSession(ctx, "zzz"); err != ErrNotFound {
		t.Fatalf("missing = %v", err)
	}
	if err := s.InsertPrompt(ctx, "DEMO-1", "a", "p", "cmd"); err != nil {
		t.Fatal(err)
	}
	if (*Session)(nil).Badge() != nil {
		t.Fatal("nil badge")
	}
}

func TestCardDir(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	s.UpsertCardMirror(ctx, CardMirror{Key: "DEMO-1"})
	s.UpsertCardMirror(ctx, CardMirror{Key: "DEMO-2"})
	if err := s.SetCardDir(ctx, "DEMO-1", "/cards/DEMO-1"); err != nil {
		t.Fatal(err)
	}
	if dirs, _ := s.CardDirs(ctx); len(dirs) != 1 || dirs["DEMO-1"] != "/cards/DEMO-1" {
		t.Fatalf("dirs = %v", dirs)
	}
	s.SetCardDir(ctx, "DEMO-1", "")
	if c, _ := s.GetCard(ctx, "DEMO-1"); c.CardDir != "" {
		t.Fatalf("card dir not cleared: %q", c.CardDir)
	}
}
