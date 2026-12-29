package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"project/internal/skills"
)

var privateSkills = skills.Store{Path: "/skills/private"}
var userSkills = skills.Store{Path: "/skills/user"}
var sharedSkills = skills.Store{Path: "/skills/shared"}

func loadSkills() []string {
	result := []string{}
	seen := map[string]bool{}
	for _, source := range []struct {
		scope string
		store skills.Store
	}{{"private", privateSkills}, {"user", userSkills}, {"shared", sharedSkills}} {
		names, err := source.store.List()
		if err != nil {
			continue
		}
		for _, name := range names {
			if len(result) >= 12 {
				break
			}
			if seen[name] {
				continue
			}
			content, err := source.store.Read(name, 2400)
			if err != nil || content == "" {
				continue
			}
			seen[name] = true
			result = append(result, name+" ("+source.scope+"):\n"+content)
		}
	}
	return result
}

func saveSkill(scope, name, content string) error {
	switch scope {
	case "", "private":
		return privateSkills.Save(name, content)
	case "user":
		return userSkills.Save(name, content)
	default:
		return skills.ErrInvalid
	}
}

func skillCommand(command string) error {
	var request struct {
		Name    string `json:"name"`
		Scope   string `json:"scope"`
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 128<<10)).Decode(&request); err != nil {
		return skills.ErrInvalid
	}
	switch command {
	case "--save-skill":
		return saveSkill(request.Scope, request.Name, request.Content)
	case "--read-skill":
		store := privateSkills
		if request.Scope == "user" {
			store = userSkills
		} else if request.Scope == "shared" {
			store = sharedSkills
		} else if request.Scope != "" && request.Scope != "private" {
			return skills.ErrInvalid
		}
		content, err := store.ReadFile(request.Name, request.Path, skills.MaxContent)
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(os.Stdout, content)
		return err
	default:
		return errors.New("unknown skill command")
	}
}
