package main

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path"
	"strings"

	"project/internal/workspace"

	"github.com/google/uuid"
)

type fileTransfer struct {
	Scope   string `json:"scope"`
	GroupID string `json:"group_id,omitempty"`
	Path    string `json:"path"`
	Size    int64  `json:"size,omitempty"`
}

func attachmentCommand(command string) error {
	reader := bufio.NewReaderSize(os.Stdin, 8192)
	header, err := reader.ReadSlice('\n')
	if err != nil {
		return workspace.ErrInvalid
	}
	var request fileTransfer
	if json.Unmarshal(header, &request) != nil {
		return workspace.ErrInvalid
	}
	switch command {
	case "--attachment-import":
		if request.Scope != "private" || !strings.HasPrefix(request.Path, "attachments/") || request.Size < 0 || request.Size > workspace.MaxAttachmentSize {
			return workspace.ErrInvalid
		}
		store := workspace.Store{Path: "/workspace/private"}
		return store.WriteReader(request.Path, reader, workspace.MaxAttachmentSize, request.Size)
	case "--attachment-export":
		var store workspace.Store
		switch request.Scope {
		case "private":
			store = workspace.Store{Path: "/workspace/private"}
		case "deliverables":
			store = workspace.Store{Path: "/workspace/deliverables"}
		case "shared":
			store = workspace.Store{Path: "/workspace/shared"}
		case "group":
			parsed, err := uuid.Parse(request.GroupID)
			if err != nil || parsed.String() != request.GroupID {
				return workspace.ErrInvalid
			}
			store = workspace.Store{Path: path.Join("/workspace/groups", request.GroupID)}
		default:
			return workspace.ErrInvalid
		}
		file, err := store.Open(request.Path)
		if err != nil {
			return err
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return err
		}
		if info.Size() > workspace.MaxAttachmentSize {
			return workspace.ErrInvalid
		}
		size, err := io.Copy(os.Stdout, io.LimitReader(file, workspace.MaxAttachmentSize+1))
		if err != nil {
			return err
		}
		if size != info.Size() || size > workspace.MaxAttachmentSize {
			return workspace.ErrInvalid
		}
		return nil
	default:
		return workspace.ErrInvalid
	}
}
