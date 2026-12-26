package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

type bootstrap struct {
	URL, Token, FileToken string
}

func readBootstrap() (bootstrap, error) {
	boot := bootstrap{
		URL:       os.Getenv("OPENBOT_RUN_URL"),
		Token:     os.Getenv("OPENBOT_RUN_TOKEN"),
		FileToken: os.Getenv("OPENBOT_GROUP_FILE_TOKEN"),
	}
	for _, key := range []string{"OPENBOT_RUN_URL", "OPENBOT_RUN_TOKEN", "OPENBOT_GROUP_FILE_TOKEN"} {
		if err := os.Unsetenv(key); err != nil {
			return bootstrap{}, errors.New("cannot clear run credentials")
		}
	}
	if boot.URL == "" || boot.Token == "" {
		return bootstrap{}, errors.New("invalid run bootstrap")
	}
	return boot, nil
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--idle" {
		if dir := os.Getenv("AGENT_BROWSER_SOCKET_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				log.Fatal(err)
			}
		}
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
		<-stop
		return
	}
	if len(os.Args) == 2 && (os.Args[1] == "--mcp-list" || os.Args[1] == "--mcp-call") {
		if err := mcpCommand(os.Args[1]); err != nil {
			log.Fatal("MCP request failed")
		}
		return
	}
	if len(os.Args) == 2 && (os.Args[1] == "--attachment-import" || os.Args[1] == "--attachment-export") {
		if err := attachmentCommand(os.Args[1]); err != nil {
			log.Fatal("attachment transfer failed")
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--workspace" {
		if err := workspaceCommand(); err != nil {
			log.Fatal("workspace operation failed")
		}
		return
	}
	if len(os.Args) == 2 && (os.Args[1] == "--save-skill" || os.Args[1] == "--read-skill") {
		if err := skillCommand(os.Args[1]); err != nil {
			log.Fatal("skill operation failed")
		}
		return
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	boot, err := readBootstrap()
	if err != nil {
		return err
	}
	if boot.FileToken != "" {
		proxy, err := startGroupDAV(boot, "127.0.0.1:8787")
		if err != nil {
			return errors.New("group file proxy unavailable")
		}
		defer proxy.Close()
	}
	data, err := json.Marshal(struct {
		Skills []string `json:"skills"`
	}{loadSkills()})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, boot.URL, bytes.NewReader(data))
	if err != nil {
		return errors.New("invalid run endpoint")
	}
	req.Header.Set("Authorization", "Bearer "+boot.Token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 7 * 24 * time.Hour, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("run request timed out")
		}
		return errors.New("run request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("control service returned HTTP %d", response.StatusCode)
	}
	return nil
}
