package bots

import (
	"encoding/json"

	"project/internal/llm"
	"project/internal/models"
)

func functionTool(name, description string, properties map[string]any, required ...string) llm.Tool {
	if required == nil {
		required = []string{}
	}
	return llm.Tool{Type: "function", Function: llm.Function{Name: name, Description: description, Parameters: map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}}}
}

func routineTools() []llm.Tool {
	return []llm.Tool{
		functionTool("list_routines", "List this Bot's scheduled routines and their IDs.", map[string]any{}),
		functionTool("save_routine", "Create or modify a recurring task requested by the user. Use five-field Cron in the user's local time or an interval in minutes. Only specify CRON_TZ if the user requests a specific timezone. Preserve the existing timezone when editing. Supply the existing ID for changes.",
			map[string]any{
				"id":              map[string]any{"type": "string"},
				"name":            map[string]any{"type": "string"},
				"prompt":          map[string]any{"type": "string"},
				"cron":            map[string]any{"type": "string"},
				"intervalMinutes": map[string]any{"type": "integer"},
				"enabled":         map[string]any{"type": "boolean"},
			}, "name", "prompt"),
		functionTool("delete_routine", "Delete a scheduled routine when explicitly requested by the user.", map[string]any{"id": map[string]any{"type": "string"}}, "id"),
	}
}

func (s Store) callRoutineTool(run models.BotRun, name, raw string) (string, error) {
	if len(raw) > 32<<10 {
		return "", ErrInvalid
	}
	var input struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		Prompt          string `json:"prompt"`
		Cron            string `json:"cron"`
		IntervalMinutes int    `json:"intervalMinutes"`
		Enabled         *bool  `json:"enabled"`
	}
	if err := json.Unmarshal([]byte(raw), &input); err != nil {
		return "", ErrInvalid
	}
	switch name {
	case "list_routines":
		result, err := s.Routines(run.UserID, run.BotID)
		if err != nil {
			return "", err
		}
		data, err := json.Marshal(result)
		return string(data), err
	case "save_routine":
		enabled := true
		if input.Enabled != nil {
			enabled = *input.Enabled
		}
		result, err := s.SaveRoutine(run.UserID, run.BotID, input.ID, RoutineForm{Name: input.Name, Prompt: input.Prompt, Cron: input.Cron, IntervalMinutes: input.IntervalMinutes, Enabled: enabled})
		if err != nil {
			return "", err
		}
		data, err := json.Marshal(result)
		return string(data), err
	case "delete_routine":
		if input.ID == "" {
			return "", ErrInvalid
		}
		return "Routine deleted.", s.DeleteRoutine(run.UserID, run.BotID, input.ID)
	default:
		return "", ErrInvalid
	}
}
