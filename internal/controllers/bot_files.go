package controllers

import (
	"errors"
	"mime"
	"net/http"
	"os"
	"path"

	"project/internal/bots"
	"project/internal/localfiles"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (ct *Ctx) botFileManager(c *gin.Context) (bots.FileManager, bool) {
	user, id := botRequest(c)
	bot, err := botStore().Bot(user, id)
	if err != nil {
		botResponse(c, nil, err)
		return bots.FileManager{}, false
	}
	manager, err := bots.BotFiles(bot, c.Query("scope"))
	if err != nil {
		botResponse(c, nil, err)
		return bots.FileManager{}, false
	}
	return manager, true
}

func (ct *Ctx) groupFileManager(c *gin.Context) (bots.FileManager, bool) {
	user, id := groupRequest(c)
	group, err := botStore().Group(user, id)
	if err != nil {
		botResponse(c, nil, err)
		return bots.FileManager{}, false
	}
	manager, err := bots.GroupFiles(group)
	if err != nil {
		botResponse(c, nil, err)
		return bots.FileManager{}, false
	}
	return manager, true
}

func workspaceFileList(c *gin.Context, manager bots.FileManager) {
	entries, err := manager.List(c.Query("path"))
	if errors.Is(err, os.ErrNotExist) {
		botResponse(c, nil, gorm.ErrRecordNotFound)
		return
	}
	botResponse(c, entries, err)
}

func workspaceFileUpload(c *gin.Context, managerFor func() (bots.FileManager, error)) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bots.MaxBotFileUpload+(2<<20))
	if err := c.Request.ParseMultipartForm(16 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			botResponse(c, nil, localfiles.ErrTooLarge)
			return
		}
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}
	manager, err := managerFor()
	if err != nil {
		botResponse(c, nil, err)
		return
	}
	headers := c.Request.MultipartForm.File["files"]
	if len(headers) == 0 || len(headers) > 100 {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	paths := c.Request.MultipartForm.Value["paths"]
	dir := c.PostForm("path")
	uploaded := make([]bots.BotFileEntry, 0, len(headers))
	var total int64
	for i, header := range headers {
		relative := header.Filename
		if len(paths) == len(headers) {
			relative = paths[i]
		}
		file, err := header.Open()
		if err != nil {
			botResponse(c, nil, bots.ErrInvalid)
			return
		}
		remaining := int64(bots.MaxBotFileUpload) - total
		if remaining <= 0 {
			file.Close()
			botResponse(c, nil, localfiles.ErrTooLarge)
			return
		}
		entry, err := manager.Upload(dir, relative, file, remaining)
		file.Close()
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				botResponse(c, nil, gorm.ErrRecordNotFound)
			} else {
				botResponse(c, nil, err)
			}
			return
		}
		total += entry.Size
		uploaded = append(uploaded, entry)
	}
	botResponse(c, uploaded, nil)
}

func workspaceFileDownload(c *gin.Context, manager bots.FileManager) {
	name := c.Query("path")
	file, info, err := manager.Open(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			c.Status(http.StatusNotFound)
		} else if errors.Is(err, bots.ErrInvalid) {
			botResponse(c, nil, bots.ErrInvalid)
		} else {
			botResponse(c, nil, err)
		}
		return
	}
	defer file.Close()
	filename := path.Base(name)
	contentType := bots.BotFileContentType(filename, file)
	c.Header("Content-Type", contentType)
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, filename, info.ModTime(), file)
}

func workspaceFileSave(c *gin.Context, manager bots.FileManager) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bots.MaxBotFileUpload+(1<<20))
	var input struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	entry, err := manager.SaveText(input.Path, input.Content)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			botResponse(c, nil, gorm.ErrRecordNotFound)
			return
		}
		botResponse(c, nil, err)
		return
	}
	botResponse(c, entry, nil)
}

func workspaceFileDelete(c *gin.Context, manager bots.FileManager) {
	if err := manager.Delete(c.Query("path")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			botResponse(c, nil, gorm.ErrRecordNotFound)
			return
		}
		botResponse(c, nil, err)
		return
	}
	botResponse(c, nil, nil)
}

func (ct *Ctx) BotFilesList(c *gin.Context) {
	manager, ok := ct.botFileManager(c)
	if !ok {
		return
	}
	workspaceFileList(c, manager)
}

func (ct *Ctx) BotFilesUpload(c *gin.Context) {
	user, id := botRequest(c)
	bot, err := botStore().Bot(user, id)
	if err != nil {
		botResponse(c, nil, err)
		return
	}
	workspaceFileUpload(c, func() (bots.FileManager, error) {
		return bots.BotFiles(bot, c.PostForm("scope"))
	})
}

func (ct *Ctx) BotFilesDownload(c *gin.Context) {
	manager, ok := ct.botFileManager(c)
	if !ok {
		return
	}
	workspaceFileDownload(c, manager)
}

func (ct *Ctx) BotFilesSave(c *gin.Context) {
	manager, ok := ct.botFileManager(c)
	if !ok {
		return
	}
	workspaceFileSave(c, manager)
}

func (ct *Ctx) BotFilesDelete(c *gin.Context) {
	manager, ok := ct.botFileManager(c)
	if !ok {
		return
	}
	workspaceFileDelete(c, manager)
}

func (ct *Ctx) GroupFilesList(c *gin.Context) {
	manager, ok := ct.groupFileManager(c)
	if !ok {
		return
	}
	workspaceFileList(c, manager)
}

func (ct *Ctx) GroupFilesUpload(c *gin.Context) {
	user, id := groupRequest(c)
	group, err := botStore().Group(user, id)
	if err != nil {
		botResponse(c, nil, err)
		return
	}
	workspaceFileUpload(c, func() (bots.FileManager, error) {
		return bots.GroupFiles(group)
	})
}

func (ct *Ctx) GroupFilesDownload(c *gin.Context) {
	manager, ok := ct.groupFileManager(c)
	if !ok {
		return
	}
	workspaceFileDownload(c, manager)
}

func (ct *Ctx) GroupFilesSave(c *gin.Context) {
	manager, ok := ct.groupFileManager(c)
	if !ok {
		return
	}
	workspaceFileSave(c, manager)
}

func (ct *Ctx) GroupFilesDelete(c *gin.Context) {
	manager, ok := ct.groupFileManager(c)
	if !ok {
		return
	}
	workspaceFileDelete(c, manager)
}
