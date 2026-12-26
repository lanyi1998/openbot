package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

func TestLocalDAVProxy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/group-turns/abc/files/中文.txt" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer file-credential" || r.Header.Get("Depth") != "1" {
			t.Error("unexpected DAV endpoint, headers or identity")
		}
		w.WriteHeader(207)
	}))
	defer upstream.Close()
	proxy, err := startGroupDAV(bootstrap{URL: upstream.URL + "/internal/group-turns/abc/execute", Token: "execute", FileToken: "file-credential"}, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	req, err := http.NewRequest("PROPFIND", "http://"+proxy.Addr+"/中文.txt?group=other", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Depth", "1")
	req.Header.Set("Authorization", "Bearer spoofed")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 207 || strings.Contains(string(body), "file-credential") {
		t.Fatalf("unexpected DAV response %d", res.StatusCode)
	}
	req.Host = "another.example"
	refused, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer refused.Body.Close()
	if refused.StatusCode != 403 {
		t.Fatal("accepted external Host")
	}
}

func TestGroupDAVWithCurlAndExecEnv(t *testing.T) {
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("curl not installed")
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/group-turns/123/files/" || r.Header.Get("Authorization") != "Bearer files" || r.Method != "PROPFIND" {
			t.Error("proxy used wrong method, path or authorization")
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(http.StatusMultiStatus)
		io.WriteString(w, "report.csv")
	}))
	defer upstream.Close()
	t.Setenv("OPENBOT_RUN_URL", upstream.URL+"/group-turns/123/execute")
	t.Setenv("OPENBOT_RUN_TOKEN", "execute")
	t.Setenv("OPENBOT_GROUP_FILE_TOKEN", "files")
	boot, err := readBootstrap()
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := startGroupDAV(boot, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	cmd := exec.Command(curl, "-q", "--noproxy", "*", "-fsS", "-X", "PROPFIND", "-H", "Depth: 1", "http://"+proxy.Addr+"/")
	out, err := cmd.Output()
	if err != nil || string(out) != "report.csv" {
		t.Fatalf("curl through loopback proxy: %q %v", out, err)
	}
}
