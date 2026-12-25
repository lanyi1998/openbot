package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"

	"project/internal/workspace"

	"github.com/google/uuid"
)

func workspaceCommand() error {
	var request workspace.Request
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 2<<20)).Decode(&request); err != nil {
		return workspace.ErrInvalid
	}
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
	switch request.Action {
	case "list":
		entries, err := store.List(request.Path)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(entries)
	case "read":
		content, err := store.Read(request.Path)
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(os.Stdout, content)
		return err
	case "write":
		if err := store.Write(request.Path, request.Content); err != nil {
			return err
		}
		_, err := fmt.Fprint(os.Stdout, "Workspace file saved.")
		return err
	default:
		return workspace.ErrInvalid
	}
}
