package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"threadline/internal/platform"
)

// The official newline-delimited App Server transport needs no listener,
// token file or forwarded control port. Only our own child is stopped.
type rpcStream interface {
	Close() error
	SetWriteDeadline(time.Time) error
	ReadJSON(any) error
	WriteJSON(any) error
}
type stdio struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *bufio.Scanner
	once   sync.Once
}

func (s *stdio) Close() error {
	s.once.Do(func() { s.input.Close(); s.cmd.Process.Kill(); s.cmd.Wait() })
	return nil
}
func (s *stdio) ReadJSON(v any) error {
	if !s.output.Scan() {
		return io.EOF
	}
	return json.Unmarshal(s.output.Bytes(), v)
}
func (s *stdio) WriteJSON(v any) error {
	timer := time.AfterFunc(5*time.Second, func() { s.cmd.Process.Kill() })
	defer timer.Stop()
	return json.NewEncoder(s.input).Encode(v)
}
func (s *stdio) SetWriteDeadline(time.Time) error { return nil }

// BundledCLI is registered during desktop initialization on Windows. Resolve
// the signed app's CLI directly without changing PATH for tools or terminals.
var BundledCLI func() (string, error)

func CLI(args ...string) (*exec.Cmd, error) {
	bin, e := exec.LookPath("codex")
	if e != nil && BundledCLI != nil {
		bin, e = BundledCLI()
	}
	if e != nil {
		return nil, e
	}

	if runtime.GOOS == "windows" && strings.EqualFold(filepath.Ext(bin), ".cmd") {
		// The npm shim is a command script. Run its installed CLI through Node
		// directly, without passing a project path through a command interpreter.
		js := filepath.Join(filepath.Dir(bin), "node_modules", "@openai", "codex", "bin", "codex.js")
		if _, e := os.Stat(js); e != nil {
			return nil, e
		}
		args = append([]string{js}, args...)
		bin = "node.exe"
	}
	cmd := exec.Command(bin, args...)
	return cmd, cmd.Err
}
func StartStdio(ctx context.Context, root string) (*Client, error) {
	cmd, e := CLI("app-server", "--listen", "stdio://")
	if e != nil {
		return nil, e
	}
	platform.HideConsole(cmd)
	cmd.Dir = root
	input, e := cmd.StdinPipe()
	if e != nil {
		return nil, e
	}
	output, e := cmd.StdoutPipe()
	if e != nil {
		input.Close()
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		input.Close()
		output.Close()
		return nil, e
	}
	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 64<<10), 64<<20)
	return initialize(ctx, &stdio{cmd: cmd, input: input, output: scanner}, "")
}
