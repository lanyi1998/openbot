package main

import (
	"os"
	"testing"
)

func TestReadBootstrapFromExecEnv(t *testing.T) {
	for _, group := range []string{"", "group-file-token"} {
		t.Setenv("OPENBOT_RUN_URL", "http://controller/execute")
		t.Setenv("OPENBOT_RUN_TOKEN", "run-token")
		t.Setenv("OPENBOT_GROUP_FILE_TOKEN", group)
		got, err := readBootstrap()
		if err != nil || got.URL != "http://controller/execute" || got.Token != "run-token" || got.FileToken != group {
			t.Fatal("incorrect run bootstrap")
		}
		for _, key := range []string{"OPENBOT_RUN_URL", "OPENBOT_RUN_TOKEN", "OPENBOT_GROUP_FILE_TOKEN"} {
			if _, ok := os.LookupEnv(key); ok {
				t.Fatalf("%s was inherited", key)
			}
		}
		if _, err := readBootstrap(); err == nil {
			t.Fatal("accepted missing credentials")
		}
	}
}
