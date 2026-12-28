package core

// DB-backed chat persistence. New flows (Recipes pane, workflow runner)
// write here; the legacy on-disk workspace layout is unaffected and
// still surfaced via ListLegacyChats.
//
// One Chat row owns N Message rows (FK ON DELETE CASCADE) and
// optionally references an Agent. settings_json carries per-chat
// preferences without requiring a schema migration for every field.
//
// Persistence is opt-in per workflow run — RunOptions.Persist toggles
// it. The runner creates a row, appends messages turn-by-turn, and
// stamps ended_at + exit_kind on the way out.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/sPROFFEs/PrAImate/internal/skills"
)

// ErrChatNotFound is returned by GetChat / DeleteChat when no row
// matches.
var ErrChatNotFound = errors.New("chat not found")

// Chat is one DB-backed conversation. Mirrors the chats table row by
// row; settings_json deserialises into Settings.
type Chat struct {
	ID            string
	Title         string
	AgentID       string // empty if the chat had no PrAImate agent (rare; e.g. direct CLI launch)
	CLIAgent      string // "claude" | "codex" | ...
	WorkspacePath string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	EndedAt       *time.Time // nil while the chat is live
	ExitKind      string     // populated by EndChat; mirrors RunOutcome
	SessionID     string     // CLI adapter session id, for interactive resume
	Settings      ChatSettings
}

// ChatSettings persists into chats.settings_json. Run settings live here.
// Add fields with `omitempty` so older rows round-trip without
// schema migration.
type ChatSettings struct {
	SkillsV2   *skills.SkillConfig      `json:"skills_v2,omitempty"`
	SkillsLock *skills.SkillVersionLock `json:"skills_lock,omitempty"`
	// SkillRuntime is the latest controlled-payload receipt for this chat. It
	// intentionally contains identity/size metadata only, never prompt bodies,
	// resources, commands, private paths, or model reasoning.
	SkillRuntime *SkillRuntimeState `json:"skill_runtime,omitempty"`
	// Model, if set, pins the CLI's model for every turn of this chat
	// (claude/openclaude --model, codex -m, opencode/praimate-code
	// --model provider/model, gemini -m). Empty means the CLI's own
	// default. CLIs without a model flag (deepseek) ignore it.
	Model string `json:"model,omitempty"`

	// Tools pins the CLI's permission level for every turn: "" (safe
	// default — read/answer only), "ask" (mid-turn Allow/Deny dialog;
	// claude/openclaude/praimate-cli; others degrade to safe), "edits"
	// (auto-approve file edits), "full" (skip approvals entirely). See
	// SingleShotOpts.Tools for the per-CLI flag mapping.
	Tools string `json:"tools,omitempty"`
	// ToolsConfigured distinguishes an explicit Safe selection (Tools is
	// empty) from an agent chat that should inherit runtime.default_tools.
	ToolsConfigured bool `json:"tools_configured,omitempty"`

	// Skills lists the IDs of skills (system-prompt fragments shipped
	// in the catalogue) that should be prepended to this chat's
	// system prompt on every turn. Per-chat — new chats inherit the
	// global default-skills list from the Skills page, then diverge
	// as the user toggles them per-chat. Skills are CLI-specific by
	// content; the catalogue tags each skill with the CLIs it targets
	// so the Skills page can group them and the chat can warn when a
	// skill isn't designed for the current CLI.
	Skills []string `json:"skills,omitempty"`

	// MCPServers lists the connected MCP server IDs enabled for this
	// conversation. Unlike the global MCP enabled flag, this is a per-chat
	// choice: only these servers are written into the CLI's project config
	// and exposed to the model when a turn runs.
	MCPServers []string `json:"mcp_servers,omitempty"`
	// MCPConfigured distinguishes an explicit empty selection (remove MCPs
	// previously generated for this chat) from an older/default chat that has
	// never configured MCP at all and must not touch project config files.
	MCPConfigured bool `json:"mcp_configured,omitempty"`

	// Surface records which GUI surface owns the chat ("studio" for
	// document-studio chats). The Chats page uses it to list studio
	// sessions separately and offer "reopen studio".
	Surface       string `json:"surface,omitempty"`
	Pinned        bool   `json:"pinned,omitempty"`
	Archived      bool   `json:"archived,omitempty"`
	FreshTerminal bool   `json:"fresh_terminal,omitempty"`

	// PinnedFiles lists workspace-relative file paths whose contents are
	// refreshed in the request context on every model call in this chat.
	PinnedFiles []string `json:"pinned_files,omitempty"`

	// RepoMap, if true, instructs the CLI or runtime to inject an ambient
	// workspace repository map (files and exported signatures) into system context.
	RepoMap bool `json:"repo_map,omitempty"`

	// Local, if set, routes this chat through a self-hosted
	// OpenAI-compatible endpoint instead of the CLI's cloud backend —
	// resolved at launch for OpenClaude, OpenCode, PrAImate Code and CLI.
	// Claude Code and Codex local routing are deliberately unsupported.
	Local *ChatLocalEndpoint `json:"local,omitempty"`
}

type SkillRuntimeDelivery struct {
	Ref    string                `json:"ref,omitempty"`
	Digest string                `json:"digest,omitempty"`
	Kind   skills.SkillBlockKind `json:"kind,omitempty"`
	Tokens int                   `json:"tokens,omitempty"`
	Bytes  int                   `json:"bytes,omitempty"`
}
type SkillRuntimeState struct {
	Diagnostics  []skills.SkillDiagnostic  `json:"diagnostics,omitempty"`
	Status       string                    `json:"status,omitempty"` // prepared | delivered | failed
	Coverage     skills.ContextCoverage    `json:"coverage,omitempty"`
	Measurement  skills.ContextMeasurement `json:"measurement,omitempty"`
	ContextEpoch int                       `json:"context_epoch,omitempty"`
	Delivered    []SkillRuntimeDelivery    `json:"delivered,omitempty"`
	SkillsTokens int                       `json:"skills_tokens,omitempty"`
	TotalTokens  int                       `json:"total_tokens,omitempty"`
	ErrorCode    string                    `json:"error_code,omitempty"`
}

// ChatLocalEndpoint is a per-chat local-LLM route.
type ChatLocalEndpoint struct {
	TLSCertificate string `json:"-"` // resolved host trust, never a chat override
	Endpoint       string `json:"endpoint,omitempty"`
	APIKey         string `json:"api_key,omitempty"`
	// Model is the backend model name at the endpoint (e.g.
	// "qwen3-coder"). Used as the chat's model when no explicit model
	// pin is set.
	Model           string `json:"model,omitempty"`
	ContextTokens   int    `json:"context_tokens,omitempty"`
	OutputTokens    int    `json:"output_tokens,omitempty"`
	ContextSource   string `json:"-"` // resolved metadata, never a persisted override
	OutputAutomatic bool   `json:"-"` // resolved mode; explicit per-chat limits remain fixed
}

// Message is one stored turn. Role is "user" | "assistant" | "tool" |
// "system" | "command" (a "!" shell turn from the GUI composer; its
// Content is the command output). Meta carries adapter-specific metadata that doesn't fit
// the role/content shape (tool name, exit codes, etc.) — opaque to
// the rest of the system.
type Message struct {
	ID      int64
	ChatID  string
	TS      time.Time
	Role    string
	Content string
	Tokens  int64 // 0 if not measured
	Meta    map[string]any
}

// CreateChatRequest groups the fields needed to start one chat row.
type CreateChatRequest struct {
	ID            string // optional; auto-generated if empty
	Title         string
	AgentID       string
	CLIAgent      string
	WorkspacePath string
	Settings      ChatSettings
}

// CreateChat inserts a new chat row and returns it. ID is generated
// from the title + a UTC timestamp if not supplied.
func (c *Core) CreateChat(ctx context.Context, req CreateChatRequest) (*Chat, error) {
	if c.store == nil {
		return nil, errors.New("CreateChat: no store configured")
	}
	if req.CLIAgent == "" {
		return nil, errors.New("CreateChat: CLIAgent required")
	}
	if req.Title == "" {
		req.Title = "untitled"
	}
	now := time.Now().UTC()
	id := req.ID
	if id == "" {
		id = chatID(now, req.Title)
	}
	if err := c.snapshotChatSkills(ctx, &req); err != nil {
		return nil, err
	}
	if err := c.retainSkillSelections(ctx, "chat:"+id, []skills.SkillScope{chatSkillScope(req.Settings)}); err != nil {
		return nil, err
	}
	settings, err := json.Marshal(req.Settings)
	if err != nil {
		return nil, fmt.Errorf("marshal chat settings: %w", err)
	}
	_, err = c.store.DB().ExecContext(ctx, `
		INSERT INTO chats (id, title, agent_id, cli_agent, workspace_path,
		                   created_at, updated_at, settings_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, id, req.Title,
		nullableText(req.AgentID), req.CLIAgent,
		nullableText(req.WorkspacePath),
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
		string(settings))
	if err != nil {
		return nil, fmt.Errorf("insert chat: %w", err)
	}
	return c.GetChat(ctx, id)
}

// GetChat fetches one chat row by id.
func (c *Core) GetChat(ctx context.Context, id string) (*Chat, error) {
	if c.store == nil {
		return nil, errors.New("GetChat: no store configured")
	}
	row := c.store.DB().QueryRowContext(ctx, chatSelectByID, id)
	ch, err := scanChat(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", ErrChatNotFound, id)
	}
	return ch, err
}

// ListChats returns DB-backed chats newest-first, up to limit. limit=0
// returns everything.
func (c *Core) ListChats(ctx context.Context, limit int) ([]Chat, error) {
	return c.listChats(ctx, `SELECT `+chatColumns+` FROM chats`, nil, limit)
}

func (c *Core) ListNativeChats(ctx context.Context, workspace string, limit int) ([]Chat, error) {
	q := `SELECT ` + chatColumns + ` FROM chats WHERE cli_agent = 'praimate-cli'`
	var args []any
	if workspace != "" {
		q += ` AND workspace_path = ?`
		args = append(args, workspace)
	}
	return c.listChats(ctx, q, args, limit)
}

// LatestNativeChat checks workspace aliases recorded by older versions before
// loading the full row. Other projects cannot crowd it out of a global limit.
func (c *Core) LatestNativeChat(ctx context.Context, workspace string) (*Chat, error) {
	if c.store == nil {
		return nil, errors.New("latest native chat: no store configured")
	}
	rows, err := c.store.DB().QueryContext(ctx, `SELECT id, COALESCE(workspace_path, '') FROM chats
		WHERE cli_agent = 'praimate-cli' ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, path string
		if err := rows.Scan(&id, &path); err != nil {
			return nil, err
		}
		if path != workspace && path != "" {
			path, _ = filepath.EvalSymlinks(path)
		}
		if path == workspace {
			if err := rows.Close(); err != nil {
				return nil, err
			}
			return c.GetChat(ctx, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return nil, errors.New("no native chat found in this workspace")
}

func (c *Core) listChats(ctx context.Context, q string, args []any, limit int) ([]Chat, error) {
	return c.chatPage(ctx, q, args, limit, 0, false)
}

func (c *Core) chatPage(ctx context.Context, q string, args []any, limit, offset int, pinsFirst bool) ([]Chat, error) {
	if c.store == nil {
		return nil, errors.New("ListChats: no store configured")
	}
	if pinsFirst {
		q += ` ORDER BY COALESCE(json_extract(settings_json,'$.pinned'),0) DESC, updated_at DESC, id DESC`
	} else {
		q += ` ORDER BY updated_at DESC, id DESC`
	}
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
		if offset > 0 {
			q += " OFFSET ?"
			args = append(args, offset)
		}
	}
	rows, err := c.store.DB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Chat
	if limit > 0 {
		out = make([]Chat, 0, min(limit, 64))
	}
	for rows.Next() {
		ch, err := scanChat(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *ch)
	}
	return out, rows.Err()
}

// EndChat stamps ended_at and exit_kind. Idempotent — re-ending a chat
// is allowed and just rewrites the stamps.
func (c *Core) EndChat(ctx context.Context, id, exitKind string) error {
	if c.store == nil {
		return errors.New("EndChat: no store configured")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := c.store.DB().ExecContext(ctx, `
		UPDATE chats SET ended_at = ?, exit_kind = ?, updated_at = ? WHERE id = ?
	`, now, exitKind, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: %s", ErrChatNotFound, id)
	}
	return nil
}

// DeleteChat removes one chat and all its messages (FK cascade).
func (c *Core) DeleteChat(ctx context.Context, id string) error {
	if c.store == nil {
		return errors.New("DeleteChat: no store configured")
	}
	chat, err := c.GetChat(ctx, id)
	if err != nil {
		return err
	}
	if chat.CLIAgent == "praimate-cli" {
		leaseCtx, release, err := c.nativeLease(ctx, "chat."+id)
		if err != nil {
			return err
		}
		defer release()
		tx, err := c.store.DB().BeginTx(leaseCtx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(leaseCtx, `DELETE FROM settings_cli WHERE key LIKE 'native.session.%' AND (json_extract(value_json, '$.chat_id') = ? OR key = ?)`, id, "native.session."+chat.SessionID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(leaseCtx, `DELETE FROM chats WHERE id = ?`, id); err != nil {
			return err
		}
		return tx.Commit()
	}
	res, err := c.store.DB().ExecContext(ctx, `DELETE FROM chats WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("%w: %s", ErrChatNotFound, id)
	}
	return nil
}

// --- Messages ----------------------------------------------------------

// AddMessage persists one turn against chat id. Also bumps the chat's
// updated_at so list ordering reflects activity.
func (c *Core) AddMessage(ctx context.Context, chatID, role, content string, meta map[string]any) (*Message, error) {
	if c.store == nil {
		return nil, errors.New("AddMessage: no store configured")
	}
	if chatID == "" {
		return nil, errors.New("AddMessage: empty chatID")
	}
	if role == "" {
		return nil, errors.New("AddMessage: empty role")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	metaJSON, _ := json.Marshal(orEmptyMeta(meta))

	tx, err := c.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	res, err := tx.ExecContext(ctx, `
		INSERT INTO messages (chat_id, ts, role, content, meta_json)
		VALUES (?, ?, ?, ?, ?)
	`, chatID, now, role, content, string(metaJSON))
	if err != nil {
		return nil, fmt.Errorf("insert message: %w", err)
	}
	id, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `UPDATE chats SET updated_at = ? WHERE id = ?`, now, chatID); err != nil {
		return nil, fmt.Errorf("touch chat updated_at: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &Message{
		ID: id, ChatID: chatID, TS: time.Now().UTC(),
		Role: role, Content: content, Meta: meta,
	}, nil
}

// ListMessages returns every message for chat id in chronological
// order. limit=0 means everything.
func (c *Core) ListMessages(ctx context.Context, chatID string, limit int) ([]Message, error) {
	if c.store == nil {
		return nil, errors.New("ListMessages: no store configured")
	}
	q := `SELECT id, chat_id, ts, role, content, tokens, meta_json
	      FROM messages WHERE chat_id = ? ORDER BY id`
	args := []any{chatID}
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := c.store.DB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	if limit > 0 {
		out = make([]Message, 0, min(limit, 128))
	}
	for rows.Next() {
		m, err := scanMessage(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

// ListRecentConversationMessages returns the latest user, assistant and command
// messages in chronological order. System instructions and internal tool payloads
// are excluded before applying the limit, so they cannot hide recent dialogue.
func (c *Core) ListRecentConversationMessages(ctx context.Context, chatID string, limit int) ([]Message, error) {
	return c.ListConversationMessagesBefore(ctx, chatID, 0, limit)
}

func (c *Core) ListConversationMessagesBefore(ctx context.Context, chatID string, before int64, limit int) ([]Message, error) {
	if c.store == nil {
		return nil, errors.New("ListRecentConversationMessages: no store configured")
	}
	if limit <= 0 {
		return nil, errors.New("ListRecentConversationMessages: limit must be positive")
	}
	rows, err := c.store.DB().QueryContext(ctx, `
		SELECT id, chat_id, ts, role, content, tokens, meta_json FROM (
			SELECT id, chat_id, ts, role, content, tokens, meta_json
			FROM messages WHERE chat_id = ? AND role IN ('user', 'assistant', 'command') AND (? = 0 OR id < ?)
			ORDER BY id DESC LIMIT ?
		) ORDER BY id`, chatID, before, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Message, 0, min(limit, 128))
	for rows.Next() {
		m, err := scanMessage(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

// --- helpers -----------------------------------------------------------

const (
	chatColumns = `id, title, agent_id, cli_agent, workspace_path,
		created_at, updated_at, ended_at, exit_kind, settings_json, session_id`

	chatSelectByID = `SELECT ` + chatColumns + ` FROM chats WHERE id = ?`
)

func scanChat(scan func(...any) error) (*Chat, error) {
	var (
		ch                                                     Chat
		agentID, workspacePath, exitKind, endedAtNS, sessionID sql.NullString
		createdAt, updatedAt, settingsJSON                     string
	)
	err := scan(&ch.ID, &ch.Title, &agentID, &ch.CLIAgent, &workspacePath,
		&createdAt, &updatedAt, &endedAtNS, &exitKind, &settingsJSON, &sessionID)
	if err != nil {
		return nil, err
	}
	if agentID.Valid {
		ch.AgentID = agentID.String
	}
	if workspacePath.Valid {
		ch.WorkspacePath = workspacePath.String
	}
	if exitKind.Valid {
		ch.ExitKind = exitKind.String
	}
	if sessionID.Valid {
		ch.SessionID = sessionID.String
	}
	ch.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	ch.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt)
	if endedAtNS.Valid {
		t, _ := time.Parse(time.RFC3339, endedAtNS.String)
		ch.EndedAt = &t
	}
	if err := json.Unmarshal([]byte(settingsJSON), &ch.Settings); err != nil {
		return nil, fmt.Errorf("decode settings_json: %w", err)
	}
	return &ch, nil
}

func scanMessage(scan func(...any) error) (*Message, error) {
	var (
		m        Message
		tokens   sql.NullInt64
		metaJSON string
		ts       string
	)
	err := scan(&m.ID, &m.ChatID, &ts, &m.Role, &m.Content, &tokens, &metaJSON)
	if err != nil {
		return nil, err
	}
	if tokens.Valid {
		m.Tokens = tokens.Int64
	}
	m.TS, _ = time.Parse(time.RFC3339, ts)
	_ = json.Unmarshal([]byte(metaJSON), &m.Meta)
	return &m, nil
}

func orEmptyMeta(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// The timestamp/title stay readable; a random suffix distinguishes same-title
// chats created in the same clock tick, including by separate processes.
func chatID(t time.Time, title string) string {
	slug := chatSlug(title)
	if slug == "" {
		slug = "chat"
	}
	return fmt.Sprintf("%s-%s-%s", t.Format("20060102-150405"), slug, rand.Text()[:12])
}

func chatSlug(s string) string {
	b := make([]byte, 0, len(s))
	prevDash := true
	for i := 0; i < len(s) && len(b) < 32; i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b = append(b, c)
			prevDash = false
		case c >= 'A' && c <= 'Z':
			b = append(b, c+('a'-'A'))
			prevDash = false
		case !prevDash:
			b = append(b, '-')
			prevDash = true
		}
	}
	// Trim trailing dash.
	for len(b) > 0 && b[len(b)-1] == '-' {
		b = b[:len(b)-1]
	}
	return string(b)
}

func (c *Core) RenameChat(ctx context.Context, chatID, newTitle string) error {
	if c.store == nil {
		return nil
	}
	_, err := c.store.DB().ExecContext(ctx, "UPDATE chats SET title = ? WHERE id = ?", newTitle, chatID)
	return err
}

func (c *Core) UpdateChatWorkspace(ctx context.Context, chatID, newWorkspacePath string) error {
	if c.store == nil {
		return errors.New("UpdateChatWorkspace: no store configured")
	}
	clean := strings.TrimSpace(newWorkspacePath)
	if clean != "" {
		var err error
		clean, err = ValidateWorkspaceDirectory(clean)
		if err != nil {
			return err
		}
	}
	_, err := c.store.DB().ExecContext(ctx,
		"UPDATE chats SET session_id = CASE WHEN COALESCE(workspace_path, '') <> ? THEN NULL ELSE session_id END, workspace_path = ?, updated_at = ? WHERE id = ?",
		clean, clean, time.Now().UTC().Format(time.RFC3339Nano), chatID)
	return err
}

// SessionPage filters before pagination so e.g. worker histories cannot crowd
// older conversations out of the Code or Documents views.
func (c *Core) SessionPage(ctx context.Context, surface, query string, offset int, status string, activity map[string]string) ([]Chat, error) {
	if offset < 0 {
		return nil, errors.New("invalid session offset")
	}
	const kind = "COALESCE(json_extract(settings_json, '$.surface'), '')"
	q := "SELECT " + chatColumns + " FROM chats WHERE " + kind
	switch surface {
	case "chat":
		q += " NOT IN ('studio','code','agent-helper','workflow','workers')"
	case "sessions":
		q += " NOT IN ('workflow','workers')"
	case "code", "studio":
		q += " = '" + surface + "'"
	default:
		return nil, errors.New("invalid session surface")
	}
	var args []any
	switch status {
	case "archived":
		q += " AND json_extract(settings_json,'$.archived') = 1"
		status = ""
	case "pinned":
		q += " AND json_extract(settings_json,'$.pinned') = 1 AND NOT COALESCE(json_extract(settings_json,'$.archived'),0)"
		status = ""
	default:
		q += " AND NOT COALESCE(json_extract(settings_json,'$.archived'),0)"
	}
	if query = strings.TrimSpace(query); query != "" {
		q += ` AND (instr(lower(title),lower(?)) OR instr(lower(cli_agent),lower(?)) OR
			instr(lower(workspace_path),lower(?)) OR instr(lower(agent_id),lower(?)) OR
			instr(lower(json_extract(settings_json,'$.model')),lower(?)) OR
			instr(lower(json_extract(settings_json,'$.local.model')),lower(?))`
		args = []any{query, query, query, query, query, query}
		if surface == "chat" || surface == "sessions" {
			q += " OR EXISTS (SELECT 1 FROM messages WHERE chat_id=chats.id AND instr(lower(content),lower(?)))"
			args = append(args, query)
		}
		q += ")"
	}
	// Apply the runtime status snapshot before LIMIT, including older live sessions.
	switch status {
	case "":
	case "live", "idle", "pending":
		ids := make([]string, 0, len(activity))
		for id, state := range activity {
			if status != "pending" || state == "pending" {
				ids = append(ids, id)
			}
		}
		data, err := json.Marshal(ids)
		if err != nil {
			return nil, err
		}
		q += " AND id "
		if status == "idle" {
			q += "NOT "
		}
		q += "IN (SELECT value FROM json_each(?))"
		args = append(args, string(data))
	default:
		return nil, errors.New("invalid session status")
	}
	// The extra row indicates another page without a second COUNT query.
	return c.chatPage(ctx, q, args, 51, offset, true)
}

// TouchCodeSession records interaction without storing terminal input.
func (c *Core) TouchCodeSession(ctx context.Context, id string, at time.Time) error {
	if c.store == nil {
		return errors.New("no store configured")
	}
	ts := at.UTC().Format(time.RFC3339Nano)
	_, err := c.store.DB().ExecContext(ctx, `UPDATE chats SET updated_at=? WHERE id=? AND updated_at < ? AND json_extract(settings_json,'$.surface')='code'`, ts, id, ts)
	return err
}

// MessagePage uses immutable message IDs instead of offsets. Read one extra
// row to detect a gap without counting or transferring the entire thread.
func (c *Core) MessagePage(ctx context.Context, id string, before, after int64) ([]Message, error) {
	if c.store == nil || id == "" || before < 0 || after < 0 || (before != 0 && after != 0) {
		return nil, errors.New("invalid message cursor")
	}
	q := "SELECT id, chat_id, ts, role, content, tokens, meta_json FROM messages WHERE chat_id=? AND id>?"
	args := []any{id, after}
	if before > 0 {
		q += " AND id<?"
		args = append(args, before)
	}
	rows, err := c.store.DB().QueryContext(ctx, q+" ORDER BY id DESC LIMIT 61", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Message, 0, 61)
	for rows.Next() {
		m, err := scanMessage(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

// These flags do not change recency or the CLI's execution settings.
func (c *Core) SetSessionFlag(ctx context.Context, id, flag string, value bool) error {
	if c.store == nil || (flag != "pinned" && flag != "archived" && flag != "fresh_terminal") {
		return errors.New("invalid session flag")
	}
	result, err := c.store.DB().ExecContext(ctx, `UPDATE chats SET settings_json=json_set(settings_json,?,json(?)) WHERE id=?`, "$."+flag, fmt.Sprint(value), id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// DuplicateSession starts with an independent identity. Copy the visible
// transcript, never a native resume token, pending turn or billable usage.
func (c *Core) DuplicateSession(ctx context.Context, id string) (string, error) {
	source, err := c.GetChat(ctx, id)
	if err != nil {
		return "", err
	}
	settings := source.Settings
	switch settings.Surface {
	case "", "chat", "studio", "code":
	default:
		return "", errors.New("only chats, Code and Documents can be duplicated")
	}
	settings.Pinned, settings.Archived, settings.SkillRuntime = false, false, nil
	settings.FreshTerminal = settings.Surface == "code" && source.CLIAgent != "praimate-cli"
	copyChat, err := c.CreateChat(ctx, CreateChatRequest{Title: "Copy of " + source.Title, AgentID: source.AgentID, CLIAgent: source.CLIAgent, WorkspacePath: source.WorkspacePath, Settings: settings})
	if err != nil {
		return "", err
	}
	_, err = c.store.DB().ExecContext(ctx, `INSERT INTO messages (chat_id,ts,role,content,meta_json)
		SELECT ?,ts,role,content,meta_json FROM messages
		WHERE chat_id=? AND role IN ('user','assistant','command') ORDER BY id`, copyChat.ID, id)
	if err != nil {
		return "", errors.Join(err, c.DeleteChat(context.WithoutCancel(ctx), copyChat.ID))
	}
	return copyChat.ID, nil
}
