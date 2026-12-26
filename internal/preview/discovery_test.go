package preview

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestProjectDiscovery(t *testing.T) {
	if os.Getenv("TL_DISCOVERY_FIXTURE") == "1" {
		l, e := net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		fmt.Println(l.Addr().(*net.TCPAddr).Port)
		http.Serve(l, http.NotFoundHandler())
		return
	}
	if os.Getenv("THREADLINE_LIVE") != "1" {
		t.Skip("requires lsof")
	}
	if _, e := exec.LookPath("lsof"); e != nil {
		t.Skip("lsof unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestProjectDiscovery$")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "TL_DISCOVERY_FIXTURE=1")
	out, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	line, e := bufio.NewReader(out).ReadString('\n')
	if e != nil {
		t.Fatal(e)
	}
	p, e := strconv.Atoi(strings.TrimSpace(line))
	if e != nil {
		t.Fatal(e)
	}
	if Discover(ctx, t.TempDir())[p] != "" {
		t.Fatal("unrelated project")
	}
	t.Setenv("HOME", filepath.Dir(root))
	if Discover(ctx, filepath.Dir(root))[p] != "" {
		t.Fatal("home project included a different workspace's port")
	}
	h := &Hub{Root: root, Origin: "http://127.0.0.1:8801"}
	defer h.CloseOwner("")
	v, e := h.Open(ctx, "alice", Routes{Root: p})
	if e != nil {
		t.Fatalf("local project port not found: %v", e)
	}
	res, e := http.Get(v.URL)
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
}
