package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestCreateChat_AutoSlugAndDefaults(t *testing.T) {
	c := newMemCore(t)
	ctx := context.Background()

	ch, err := c.CreateChat(ctx, CreateChatRequest{
		Title:    "Refactor the Launcher!",
		CLIAgent: "claude",
	})
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}
	if ch.ID == "" || !strings.Contains(ch.ID, "refactor-the-launcher") {
		t.Fatalf("expected slug-ish id, got %q", ch.ID)
	}
	if ch.Title != "Refactor the Launcher!" {
		t.Fatalf("title lost: %q", ch.Title)
	}
	if ch.EndedAt != nil {
		t.Fatal("EndedAt should be nil for a new chat")
	}
}

func TestCreateChat_RejectsMissingCLIAgent(t *testing.T) {
	c := newMemCore(t)
	if _, err := c.CreateChat(context.Background(), CreateChatRequest{Title: "x"}); err == nil {
		t.Fatal("expected CLIAgent-required error")
	}
}

func TestChatIDsAreUniqueWithSameTitleAndTimestamp(t *testing.T) {
	stamp := time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)
	seen := make(map[string]bool)
	for range 100 {
		id := chatID(stamp, "Repeated title")
		if seen[id] {
			t.Fatalf("same-title chats in the same clock tick collide: %s", id)
		}
		seen[id] = true
		if !strings.HasPrefix(id, "20261105-100000-") || !strings.Contains(id, "repeated-title") {
			t.Fatalf("chat ID lost its readable timestamp/title: %s", id)
		}
	}
}

func TestAddMessage_BumpsChatUpdatedAt(t *testing.T) {
	c := newMemCore(t)
	ctx := context.Background()
	ch, _ := c.CreateChat(ctx, CreateChatRequest{Title: "msg test", CLIAgent: "claude"})

	_, err := c.AddMessage(ctx, ch.ID, "user", "hi", nil)
	if err != nil {
		t.Fatalf("AddMessage: %v", err)
	}
	_, _ = c.AddMessage(ctx, ch.ID, "assistant", "hello", nil)

	msgs, _ := c.ListMessages(ctx, ch.ID, 0)
	if len(msgs) != 2 || msgs[0].Role != "user" || msgs[1].Role != "assistant" {
		t.Fatalf("messages out of order: %+v", msgs)
	}
}

func TestAddMessage_PreservesUnicode(t *testing.T) {
	c := newMemCore(t)
	ctx := context.Background()
	ch, _ := c.CreateChat(ctx, CreateChatRequest{Title: "unicode", CLIAgent: "claude"})
	want := "Canción, pingüino, ¿qué tal? — € 😀 e\u0301"
	if _, err := c.AddMessage(ctx, ch.ID, "user", want, nil); err != nil {
		t.Fatalf("AddMessage: %v", err)
	}
	msgs, err := c.ListMessages(ctx, ch.ID, 0)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if len(msgs) != 1 || msgs[0].Content != want {
		t.Fatalf("Unicode message changed: %#v", msgs)
	}
}

func TestListRecentConversationMessagesReturnsTailWithoutInternalMessages(t *testing.T) {
	c := newMemCore(t)
	ctx := context.Background()
	chat, err := c.CreateChat(ctx, CreateChatRequest{Title: "recent dialogue", CLIAgent: "praimate-cli"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := c.CreateChat(ctx, CreateChatRequest{Title: "another dialogue", CLIAgent: "praimate-cli"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for i := range 25 {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		if i == 24 {
			role = "command"
		}
		message, err := c.AddMessage(ctx, chat.ID, role, fmt.Sprintf("message-%02d", i), map[string]any{"interrupted": i == 23})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, message.ID)
	}
	for range 25 {
		for _, role := range []string{"system", "tool"} {
			if _, err := c.AddMessage(ctx, chat.ID, role, "internal", nil); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := c.AddMessage(ctx, other.ID, "assistant", "another chat", nil); err != nil {
			t.Fatal(err)
		}
	}
	messages, err := c.ListRecentConversationMessages(ctx, chat.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 20 {
		t.Fatalf("want 20 recent visible messages, got %d", len(messages))
	}
	for i, message := range messages {
		if message.ID != ids[i+5] || message.Content != fmt.Sprintf("message-%02d", i+5) {
			t.Fatalf("wrong chat, oldest messages or wrong order: %+v", message)
		}
	}
	if messages[18].Meta["interrupted"] != true || messages[19].Role != "command" {
		t.Fatal("partial reply metadata or command output lost")
	}
	older, err := c.ListConversationMessagesBefore(ctx, chat.ID, messages[0].ID, 20)
	if err != nil || len(older) != 5 || older[0].ID != ids[0] || older[4].ID != ids[4] {
		t.Fatalf("older visible transcript: %+v, %v", older, err)
	}
	// The existing API still returns the first messages when given a limit.
	first, err := c.ListMessages(ctx, chat.ID, 1)
	if err != nil || len(first) != 1 || first[0].ID != ids[0] {
		t.Fatalf("ListMessages contract changed: %+v, %v", first, err)
	}
	for _, limit := range []int{0, -1} {
		if _, err := c.ListRecentConversationMessages(ctx, chat.ID, limit); err == nil {
			t.Fatalf("accepted unbounded history limit %d", limit)
		}
	}
	missing, err := c.ListRecentConversationMessages(ctx, "missing", 20)
	if err != nil || len(missing) != 0 {
		t.Fatalf("empty history: %+v, %v", missing, err)
	}
}

func TestLatestNativeChatIsNotHiddenByOtherWorkspaces(t *testing.T) {
	c := newMemCore(t)
	ctx := context.Background()
	workspace := t.TempDir()
	chat, err := c.CreateChat(ctx, CreateChatRequest{ID: "fixture-chat", Title: "Resume here", CLIAgent: "praimate-cli", WorkspacePath: workspace})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.store.DB().ExecContext(ctx, `WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<1001)
		INSERT INTO chats(id,title,cli_agent,workspace_path,created_at,updated_at)
		SELECT 'fixture-other-'||n,'Other workspace','praimate-cli',?,? ,? FROM seq`, t.TempDir(), "2099-01-01T00:00:00Z", "2099-01-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	latest, err := c.LatestNativeChat(ctx, workspace)
	if err != nil || latest.ID != chat.ID {
		t.Fatalf("latest native chat in this workspace: %+v, %v", latest, err)
	}
}

func TestEndChat_StampsExitKind(t *testing.T) {
	c := newMemCore(t)
	ctx := context.Background()
	ch, _ := c.CreateChat(ctx, CreateChatRequest{Title: "x", CLIAgent: "claude"})
	if err := c.EndChat(ctx, ch.ID, string(OutcomeCompleted)); err != nil {
		t.Fatalf("EndChat: %v", err)
	}
	got, _ := c.GetChat(ctx, ch.ID)
	if got.EndedAt == nil || got.ExitKind != string(OutcomeCompleted) {
		t.Fatalf("EndChat didn't stamp: %+v", got)
	}
}

func TestEndChat_NotFound(t *testing.T) {
	c := newMemCore(t)
	err := c.EndChat(context.Background(), "ghost", "x")
	if !errors.Is(err, ErrChatNotFound) {
		t.Fatalf("expected ErrChatNotFound, got %v", err)
	}
}

func TestDeleteChat_CascadesMessages(t *testing.T) {
	c := newMemCore(t)
	ctx := context.Background()
	ch, _ := c.CreateChat(ctx, CreateChatRequest{Title: "del", CLIAgent: "claude"})
	_, _ = c.AddMessage(ctx, ch.ID, "user", "first", nil)
	_, _ = c.AddMessage(ctx, ch.ID, "assistant", "second", nil)

	if err := c.DeleteChat(ctx, ch.ID); err != nil {
		t.Fatalf("DeleteChat: %v", err)
	}
	msgs, _ := c.ListMessages(ctx, ch.ID, 0)
	if len(msgs) != 0 {
		t.Fatalf("messages survived chat deletion: %+v", msgs)
	}
}

func TestListChats_NewestFirst(t *testing.T) {
	c := newMemCore(t)
	ctx := context.Background()
	a, _ := c.CreateChat(ctx, CreateChatRequest{Title: "alpha", CLIAgent: "claude"})
	_, _ = c.CreateChat(ctx, CreateChatRequest{Title: "beta", CLIAgent: "claude"})
	_, _ = c.CreateChat(ctx, CreateChatRequest{Title: "gamma", CLIAgent: "claude"})

	// Touch alpha last so it bubbles to the top via updated_at.
	_, _ = c.AddMessage(ctx, a.ID, "user", "ping", nil)

	chats, err := c.ListChats(ctx, 0)
	if err != nil {
		t.Fatalf("ListChats: %v", err)
	}
	if len(chats) != 3 {
		t.Fatalf("want 3, got %d", len(chats))
	}
	if chats[0].Title != "alpha" {
		t.Fatalf("expected alpha first (most-recent activity), got %q", chats[0].Title)
	}
}

func TestSessionPageScopesSearchAndRecency(t *testing.T) {
	c, ctx := newMemCore(t), context.Background()
	create := func(surface, title string) *Chat {
		ch, err := c.CreateChat(ctx, CreateChatRequest{Title: title, CLIAgent: "codex", Settings: ChatSettings{Surface: surface}})
		if err != nil {
			t.Fatal(err)
		}
		return ch
	}
	old := create("code", "first")
	ch := create("", "ordinary")
	if _, err := c.AddMessage(ctx, ch.ID, "user", "needle_100%", nil); err != nil {
		t.Fatal(err)
	}
	create("studio", "document")
	for i := 0; i < 51; i++ {
		create("code", fmt.Sprintf("needle%d", i))
	}
	for i := 0; i < 201; i++ {
		create("workers", "needle")
	}
	check := func(surface, query string, offset, count int, first string) {
		t.Helper()
		rows, err := c.SessionPage(ctx, surface, query, offset, "", nil)
		if err != nil || len(rows) != count || first != "" && rows[0].ID != first {
			t.Fatalf("%s %q offset %d: got %d, want %d first %q, err %v", surface, query, offset, len(rows), count, first, err)
		}
	}
	check("chat", "needle", 0, 1, ch.ID)
	check("chat", "_100%", 0, 1, ch.ID)
	check("chat", "_101%", 0, 0, "")
	check("studio", "", 0, 1, "")
	check("code", "", 50, 2, "")
	activity := map[string]string{old.ID: "live", ch.ID: "pending"}
	for filter, id := range map[string]string{"live": old.ID, "pending": ch.ID} {
		rows, err := c.SessionPage(ctx, "sessions", "", 0, filter, activity)
		if err != nil || len(rows) == 0 || rows[len(rows)-1].ID != id {
			t.Fatalf("filter %s: %v %v", filter, rows, err)
		}
	}
	if rows, err := c.SessionPage(ctx, "chat", "needle", 0, "idle", activity); err != nil || len(rows) != 0 {
		t.Fatal("idle included pending", err)
	}
	check("sessions", "needle", 0, 51, "")
	if err := c.TouchCodeSession(ctx, old.ID, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	check("code", "", 0, 51, old.ID)
	if _, err := c.SessionPage(ctx, "garbage", "", 0, "", nil); err == nil {
		t.Fatal("invalid scope")
	}
}

func TestSessionPageOrganizationAndMessageCursors(t *testing.T) {
	c, ctx := newMemCore(t), context.Background()
	ch, err := c.CreateChat(ctx, CreateChatRequest{Title: "History", CLIAgent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1000; i++ {
		if _, err := c.AddMessage(ctx, ch.ID, "user", "needle", nil); err != nil {
			t.Fatal(err)
		}
	}
	page := func(before, after int64) []Message {
		m, e := c.MessagePage(ctx, ch.ID, before, after)
		if e != nil {
			t.Fatal(e)
		}
		return m
	}
	tail := page(0, 0)
	if len(tail) != 61 || len(page(tail[1].ID, 0)) != 61 || len(page(0, tail[59].ID)) != 1 || len(page(0, tail[60].ID)) != 0 {
		t.Fatal("cursor boundary")
	}
	if _, e := c.MessagePage(ctx, ch.ID, 5, 10); e == nil {
		t.Fatal("mixed cursor")
	}
	if err = c.SetChatSessionID(ctx, ch.ID, "native-session"); err != nil {
		t.Fatal(err)
	}
	if err = c.UpdateChatSettings(ctx, ch.ID, func(s *ChatSettings) {
		s.Model = "changed"
		if e := c.SetSessionFlag(ctx, ch.ID, "pinned", true); e != nil {
			t.Fatal(e)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if fresh, e := c.GetChat(ctx, ch.ID); e != nil || fresh.Settings.Model != "changed" || !fresh.Settings.Pinned {
		t.Fatal("concurrent update lost pin or model", e)
	}
	id, err := c.DuplicateSession(ctx, ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	copyChat, err := c.GetChat(ctx, id)
	if err != nil || copyChat.SessionID != "" || copyChat.Settings.Pinned {
		t.Fatalf("copy identity %v %v", copyChat, err)
	}
	if transcript, e := c.ListMessages(ctx, id, 0); e != nil || len(transcript) != 1000 || transcript[999].ID == tail[60].ID {
		t.Fatal("copy transcript", e)
	}
	list := func(status string) []Chat {
		chs, e := c.SessionPage(ctx, "sessions", "needle", 0, status, nil)
		if e != nil {
			t.Fatal(e)
		}
		return chs
	}
	if all := list(""); len(all) != 2 || all[0].ID != ch.ID || len(list("pinned")) != 1 {
		t.Fatal("pins")
	}
	if err = c.SetSessionFlag(ctx, ch.ID, "archived", true); err != nil {
		t.Fatal(err)
	}
	if len(list("")) != 1 || len(list("pinned")) != 0 || len(list("archived")) != 1 {
		t.Fatal("archive visibility")
	}
	if err = c.SetSessionFlag(ctx, ch.ID, "archived", false); err != nil || len(list("")) != 2 {
		t.Fatal("restore", err)
	}
	if err = c.SetSessionFlag(ctx, ch.ID, "tools", true); err == nil {
		t.Fatal("unexpected flag")
	}
}
