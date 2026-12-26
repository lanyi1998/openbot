package bots

import (
	"context"
	"encoding/xml"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"project/internal/models"
	"project/internal/workspace"

	"github.com/google/uuid"
)

func TestGroupDAVTransfersAndConflicts(t *testing.T) {
	root := t.TempDir()
	manager := FileManager{root: root, store: workspace.Store{Path: root}}
	request := func(method, name, data, match string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, name, strings.NewReader(data))
		r.Header.Set("Depth", "1")
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		w := httptest.NewRecorder()
		manager.serveDAV(w, r)
		return w
	}
	if w := request("PUT", "/a%20b.txt", "first", ""); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if w := request("PROPFIND", "/", "", ""); w.Code != 207 || !strings.Contains(w.Body.String(), "a%20b.txt") || xml.Unmarshal(w.Body.Bytes(), new(struct{ XMLName xml.Name })) != nil {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	got := request("GET", "/a%20b.txt", "", "")
	tag := got.Header().Get("ETag")
	if got.Code != 200 || got.Body.String() != "first" || tag == "" {
		t.Fatalf("get: %d %q %q", got.Code, got.Body, tag)
	}
	if w := request("PUT", "/a%20b.txt", "oops", ""); w.Code != 428 {
		t.Fatalf("unconditional overwrite: %d", w.Code)
	}
	results := make(chan int, 2)
	for _, content := range []string{"second", "another"} {
		go func() { results <- request("PUT", "/a%20b.txt", content, tag).Code }()
	}
	a, b := <-results, <-results
	if !(a == 204 && b == 412 || a == 412 && b == 204) {
		t.Fatalf("concurrent writes: %d %d", a, b)
	}
	if w := request("DELETE", "/a%20b.txt", "", tag); w.Code != 412 {
		t.Fatalf("stale delete: %d", w.Code)
	}
	if _, err := manager.workspaceAction(workspace.Request{Action: "write", Path: "new.txt", Content: "ok"}); err != nil {
		t.Fatal(err)
	}
	if w := request("GET", "/new.txt", "", ""); w.Body.String() != "ok" {
		t.Fatalf("workspace: %d %q", w.Code, w.Body)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/link/secret", "/%2e%2e/escape", "/.hidden", "/a//file"} {
		if w := request("PUT", p, "bad", ""); w.Code < 400 {
			t.Fatalf("accepted %s: %d", p, w.Code)
		}
	}
}

func TestGroupDAVTurnCredentials(t *testing.T) {
	store := testStore(t)
	group := models.GroupChat{ID: uuid.NewString(), UserID: 42, Name: "A"}
	bot := models.Bot{UserID: 42, ID: uuid.NewString()}
	if err := store.DB.Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	live, cancel := context.WithCancel(context.Background())
	defer cancel()
	turn := &activeGroupTurn{ctx: live, fileCtx: live, bot: bot, exec: &groupExecution{group: group}, token: "execution", fileToken: "files"}
	t.Chdir(t.TempDir())
	s := NewScheduler(store, nil, &DockerRuntime{HostMode: true}, 1)
	s.groupTurns = map[string]*activeGroupTurn{"turn": turn}
	check := func(id, token string, want int) {
		t.Helper()
		r := httptest.NewRequest("OPTIONS", "/", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.ServeGroupDAV(w, r, id, "/")
		if w.Code != want {
			t.Fatalf("%s: got %d want %d", id, w.Code, want)
		}
	}
	check("turn", "execution", 401)
	check("another", "files", 401)
	check("turn", "files", 403)
	member := models.GroupMember{GroupID: group.ID, BotID: bot.ID}
	if err := store.DB.Create(&member).Error; err != nil {
		t.Fatal(err)
	}
	turn.exec.membership = map[string]uint64{bot.ID: member.ID}
	check("turn", "files", 204)
	if err := store.DB.Delete(&member).Error; err != nil {
		t.Fatal(err)
	}
	check("turn", "files", 403)
	cancel()
	check("turn", "files", 401)
}

func TestGroupPromptKeepsDAVInstructions(t *testing.T) {
	s := NewScheduler(testStore(t), nil, nil, 1)
	exec := &groupExecution{scheduler: s, group: models.GroupChat{ID: uuid.NewString(), UserID: 42, Rules: strings.Repeat("x", 12000)}, run: models.GroupRun{UserID: 42}}
	messages, err := exec.buildTurnMessages(models.Bot{ID: uuid.NewString(), UserID: 42, Description: strings.Repeat("x", 6000)}, models.GroupTurnMember, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) == 0 || messages[0].Role != "system" || !strings.Contains(messages[0].Content, "127.0.0.1:8787") || !strings.Contains(messages[0].Content, "PROPFIND") || !strings.Contains(messages[0].Content, "If-Match") {
		t.Fatal("group file instructions were lost when reducing the system prompt")
	}
}

func TestGroupDAVMembershipAndIsolation(t *testing.T) {
	t.Chdir(t.TempDir())
	store := testStore(t)
	s := NewScheduler(store, nil, &DockerRuntime{HostMode: true}, 2)
	createBot := func(name string) models.Bot {
		t.Helper()
		b, err := store.Create(42, BotForm{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	member, owner := createBot("new member"), createBot("coordinator")
	create := func(name string) string {
		t.Helper()
		group, err := store.CreateGroup(42, GroupForm{Name: name, BotIDs: []string{owner.ID}})
		if err != nil {
			t.Fatal(err)
		}
		return group.ID
	}
	a, b := create("A"), create("B")
	update := func(id string, ids ...string) {
		t.Helper()
		if _, err := store.UpdateGroup(42, id, GroupForm{Name: id, BotIDs: ids, CoordinatorBotID: owner.ID}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.groupTurns = make(map[string]*activeGroupTurn)
	begin := func(id string, bot models.Bot) string {
		t.Helper()
		ge, err := s.loadGroupExecution(models.GroupRun{ID: uuid.NewString(), UserID: 42, GroupID: id})
		if err != nil {
			t.Fatal(err)
		}
		turn := uuid.NewString()
		s.groupTurns[turn] = &activeGroupTurn{ctx: ctx, fileCtx: ctx, exec: ge, bot: bot, turnID: turn, fileToken: uuid.NewString()}
		return turn
	}
	query := func(id, token, method, file string, src io.Reader, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, file, src)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.ServeGroupDAV(w, req, id, req.URL.Path)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, file, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	call := func(id, method, file, content string, want int) string {
		t.Helper()
		return query(id, s.groupTurns[id].fileToken, method, file, strings.NewReader(content), want)
	}
	workspaceRead := func(id string) (string, error) {
		t.Helper()
		turn := s.groupTurns[id]
		ctx := withGroupTurnContext(ctx, &groupTurnContext{exec: turn.exec, bot: turn.bot, turnID: id})
		return s.callWorkspace(ctx, models.BotRun{ID: id, UserID: 42, BotID: turn.bot.ID}, "workspace_read", `{"scope":"group","path":"shared.txt"}`)
	}
	first := begin(a, owner)
	call(first, "PUT", "/shared.txt", "from A", 201)
	update(a, owner.ID, member.ID)
	update(b, owner.ID, member.ID)
	turnA, turnB := begin(a, member), begin(b, member)
	if call(turnA, "GET", "/shared.txt", "", 200) != "from A" {
		t.Fatal("new member cannot see older files")
	}
	call(turnB, "GET", "/shared.txt", "", 404)
	call(turnB, "PUT", "/shared.txt", "from B", 201)
	if call(turnA, "GET", "/shared.txt", "", 200) != "from A" || call(turnB, "GET", "/shared.txt", "", 200) != "from B" {
		t.Fatal("cross-group file access")
	}
	for id, want := range map[string]string{turnA: "from A", turnB: "from B"} {
		if got, err := workspaceRead(id); err != nil || got != want {
			t.Fatalf("workspace of %s: %q %v", id, got, err)
		}
	}
	query(turnB, s.groupTurns[turnA].fileToken, "GET", "/shared.txt", nil, 401)
	update(a, member.ID, owner.ID)
	call(turnA, "GET", "/shared.txt", "", 200)
	// Revoke access after the request has been admitted, while its body is being read.
	body := iotest.OneByteReader(strings.NewReader("partial"))
	source := &revokeOnRead{Reader: body, revoke: func() { update(a, owner.ID) }}
	query(turnA, s.groupTurns[turnA].fileToken, "PUT", "/pending.txt", source, 403)
	call(first, "GET", "/pending.txt", "", 404)
	for _, method := range []string{"GET", "PROPFIND", "PUT", "DELETE"} {
		call(turnA, method, "/shared.txt", "", 403)
	}
	if _, err := workspaceRead(turnA); err == nil {
		t.Fatal("workspace still accessible after leaving A")
	}
	if got, err := workspaceRead(turnB); err != nil || got != "from B" {
		t.Fatalf("unaffected group B: %q %v", got, err)
	}
	call(turnB, "GET", "/shared.txt", "", 200)
	update(a, owner.ID, member.ID)
	call(turnA, "GET", "/shared.txt", "", 403)
	rejoined := begin(a, member)
	call(rejoined, "PUT", "/new.txt", "after rejoining", 201)
	if call(first, "GET", "/new.txt", "", 200) != "after rejoining" {
		t.Fatal("other member cannot see upload")
	}
	cancel()
	call(rejoined, "GET", "/shared.txt", "", 401)
}

type revokeOnRead struct {
	io.Reader
	revoke func()
}

func (r *revokeOnRead) Read(buf []byte) (int, error) {
	n, err := r.Reader.Read(buf)
	if n > 0 && r.revoke != nil {
		r.revoke()
		r.revoke = nil
	}
	return n, err
}
