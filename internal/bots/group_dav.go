package bots

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"

	"project/internal/localfiles"
	"project/internal/models"
	"project/internal/workspace"

	"golang.org/x/net/webdav"
)

// The caller supplies only a turn ID. The owner, Bot and group come from the
// live turn; check membership again even when a turn has already started.
func (s *Scheduler) authorizedGroupFiles(ctx context.Context, exec *groupExecution, bot models.Bot) (FileManager, error) {
	group := exec.group
	if exec.membership[bot.ID] == 0 || bot.UserID != group.UserID || !validGroupID(group.ID) {
		return FileManager{}, ErrUnauthorized
	}
	db := s.Store.DB.WithContext(ctx)
	members := db.Model(&models.GroupMember{}).Select("group_id").Where("bot_id = ? AND id = ?", bot.ID, exec.membership[bot.ID])
	var current models.GroupChat
	if err := db.Where("id = ? AND user_id = ? AND id IN (?)", group.ID, bot.UserID, members).First(&current).Error; err != nil {
		return FileManager{}, err
	}
	if runtime, ok := s.Runtime.(*DockerRuntime); ok && runtime.HostMode {
		return groupFilesAt("data", current)
	}
	return GroupFiles(current)
}

func (s *Scheduler) ServeGroupDAV(w http.ResponseWriter, r *http.Request, turnID, filePath string) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	turn := s.groupTurns[turnID]
	s.mu.Unlock()
	if !ok || token == "" || turn == nil || subtle.ConstantTimeCompare([]byte(token), []byte(turn.fileToken)) != 1 {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	turn.mu.Lock()
	live := turn.fileCtx
	turn.mu.Unlock()
	if live == nil || live.Err() != nil || turn.ctx.Err() != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(live, cancel)
	defer stop()
	manager, err := s.authorizedGroupFiles(ctx, turn.exec, turn.bot)
	if err != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	r = r.Clone(ctx)
	r.URL.Path, r.URL.RawPath = filePath, ""
	if r.Method == http.MethodPut {
		// Stream to the existing atomic writer, rechecking the grant before
		// the reader signals completion and the new file is published.
		r.Body = &turnUpload{ReadCloser: r.Body, check: func() error {
			if ctx.Err() != nil || live.Err() != nil || turn.ctx.Err() != nil {
				return ErrUnauthorized
			}
			if _, err := s.authorizedGroupFiles(ctx, turn.exec, turn.bot); err != nil {
				return os.ErrPermission
			}
			return nil
		}}
	}
	manager.serveDAV(w, r)
}

type turnUpload struct {
	io.ReadCloser
	check func() error
}

func (u *turnUpload) Read(p []byte) (int, error) {
	n, err := u.ReadCloser.Read(p)
	if err == io.EOF {
		if denied := u.check(); denied != nil {
			return n, denied
		}
	}
	return n, err
}

func (m FileManager) workspaceAction(req workspace.Request) (string, error) {
	if err := m.ensureRoot(); err != nil {
		return "", err
	}
	switch req.Action {
	case "list":
		entries, err := m.store.List(req.Path)
		if err != nil {
			return "", err
		}
		data, err := json.Marshal(entries)
		return string(data), err
	case "read":
		return m.store.Read(req.Path)
	case "write":
		if len(req.Content) > workspace.MaxFileSize {
			return "", ErrInvalid
		}
		_, err := m.Upload("", req.Path, strings.NewReader(req.Content), workspace.MaxFileSize)
		return "Workspace file saved.", err
	}
	return "", ErrInvalid
}

// The WebDAV library handles XML properties, HTTP ranges and conditional
// reads. Resolve every entry through the same confined paths as workspace tools.
type groupDAVFS struct {
	webdav.Dir
	store workspace.Store
}

func (fs groupDAVFS) OpenFile(_ context.Context, name string, flag int, _ os.FileMode) (webdav.File, error) {
	if flag != os.O_RDONLY {
		return nil, os.ErrPermission
	}
	return fs.store.OpenEntry(strings.TrimSuffix(strings.TrimPrefix(name, "/"), "/"), true)
}

func (fs groupDAVFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	f, err := fs.OpenFile(ctx, name, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}

const davMethods = "OPTIONS, PROPFIND, GET, HEAD, PUT, DELETE"

func (m FileManager) serveDAV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Allow", davMethods)
	if !strings.HasPrefix(r.URL.Path, "/") || strings.Contains(r.URL.Path, "//") || path.Clean(r.URL.Path) != strings.TrimSuffix(r.URL.Path, "/") && r.URL.Path != "/" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if err := m.ensureRoot(); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	switch r.Method {
	case http.MethodOptions:
		w.Header().Set("DAV", "1")
		w.WriteHeader(http.StatusNoContent)
	case "PROPFIND", http.MethodGet, http.MethodHead:
		if r.Method == "PROPFIND" {
			if r.Header.Get("Depth") == "" {
				r.Header.Set("Depth", "1")
			}
			if depth := r.Header.Get("Depth"); depth != "0" && depth != "1" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		}
		handler := webdav.Handler{FileSystem: groupDAVFS{store: m.store}, LockSystem: webdav.NewMemLS()}
		handler.ServeHTTP(w, r)
	case http.MethodPut, http.MethodDelete:
		m.mutateDAV(w, r)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

// Match x/net/webdav's default ETag for the open file, including nanoseconds.
func fileVersion(info os.FileInfo) string {
	return fmt.Sprintf("\"%x%x\"", info.ModTime().UnixNano(), info.Size())
}

func (m FileManager) mutateDAV(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" || strings.TrimSpace(name) != name || strings.HasSuffix(name, "/") || r.Header.Get("Content-Range") != "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	lock := m.writeLock()
	lock.Lock()
	defer lock.Unlock()
	if r.Context().Err() != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	file, info, err := m.Open(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	exists := err == nil
	if exists {
		file.Close()
	}
	match, none := r.Header.Get("If-Match"), r.Header.Get("If-None-Match")
	if match != "" && (!exists || match != fileVersion(info)) ||
		exists && (none == "*" || none == fileVersion(info)) {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	if exists && match == "" {
		http.Error(w, "Supply the file ETag in If-Match", http.StatusPreconditionRequired)
		return
	}
	if r.Method == http.MethodDelete {
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		err = m.delete(name)
	} else {
		if r.ContentLength > MaxBotFileUpload {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		_, err = m.upload("", name, r.Body, MaxBotFileUpload)
	}
	switch {
	case errors.Is(err, ErrUnauthorized):
		w.WriteHeader(http.StatusUnauthorized)
	case errors.Is(err, os.ErrPermission):
		w.WriteHeader(http.StatusForbidden)
	case errors.Is(err, localfiles.ErrTooLarge):
		w.WriteHeader(http.StatusRequestEntityTooLarge)
	case errors.Is(err, ErrInvalid):
		w.WriteHeader(http.StatusBadRequest)
	case err != nil:
		w.WriteHeader(http.StatusInternalServerError)
	case !exists:
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
