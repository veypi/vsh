package bench

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/veypi/vsh"
	"github.com/veypi/vsh/server"
)

func benchmarkOutputStdout1MiB(b *testing.B) {
	const size = 1 << 20
	content := strings.Repeat("x", size)
	files := []fixtureFile{{name: "/bench/output/input.bin", content: content}}
	runtime, err := vsh.New(
		vsh.WithFileSystem(vsh.CustomFileSystem(newOrderedFactory("memory", files), "/home/agent")),
		vsh.WithLimits(vsh.Limits{MaxFileBytes: 2 * size, MaxStdoutBytes: 2 * size}),
	)
	must(b, err, "create runtime")
	benchmarkWarmSessionScript(b, runtime, "cat /bench/output/input.bin\n", content, size)
}

func benchmarkOutputANSIStrip(b *testing.B) {
	input := strings.Repeat("\x1b[31mred\x1b[0m\n", 10000)
	want := strings.Repeat("red\n", 10000)
	files := []fixtureFile{{name: "/bench/output/ansi.txt", content: input}}
	runtime, err := vsh.New(
		vsh.WithFileSystem(vsh.CustomFileSystem(newOrderedFactory("memory", files), "/home/agent")),
		vsh.WithLimits(vsh.Limits{MaxFileBytes: int64(len(input) + 1), MaxStdoutBytes: int64(len(input) + 1)}),
	)
	must(b, err, "create runtime")
	benchmarkWarmSessionScript(b, runtime, "cat /bench/output/ansi.txt\n", want, int64(len(input)))
}

func benchmarkOutputInteractiveExec(b *testing.B) {
	runtime, err := runtimeWithCloneFixture("memory", nil)
	must(b, err, "create runtime")
	request := &vsh.ExecutionRequest{Script: "echo hi\n", Interactive: true}
	benchmarkWarmSessionExecution(b, runtime, request, "hi\n", 0)
}

func benchmarkOutputInteract(b *testing.B) {
	const want = "~$ hi\n~$ "
	runtime, err := runtimeWithCloneFixture("memory", nil)
	must(b, err, "create runtime")
	session, err := runtime.NewSession(context.Background())
	must(b, err, "create session")
	ctx := context.Background()
	run := func() (*vsh.InteractiveResult, string, error) {
		var output bytes.Buffer
		result, err := session.Interact(ctx, &vsh.InteractiveRequest{
			Stdin:  strings.NewReader("echo hi\nexit\n"),
			Stdout: &output,
			Stderr: &output,
		})
		return result, output.String(), err
	}
	validate := func() {
		result, output, err := run()
		must(b, err, "interactive session")
		require(b, result != nil && result.ExitCode == 0, "interactive exit = %#v, want 0", result)
		require(b, output == want, "interactive output = %q, want %q", output, want)
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		result, output, err := run()
		must(b, err, "interactive session")
		require(b, result != nil && result.ExitCode == 0, "interactive exit = %#v, want 0", result)
		require(b, len(output) == len(want), "interactive output length = %d, want %d", len(output), len(want))
	}
	b.StopTimer()
	validate()
	markValidated(b)
}

type benchmarkRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type benchmarkRPCClient struct {
	conn   net.Conn
	encode *json.Encoder
	decode *json.Decoder
	nextID int
}

func (c *benchmarkRPCClient) call(method string, params any) (benchmarkRPCResponse, error) {
	c.nextID++
	request := map[string]any{"jsonrpc": "2.0", "id": c.nextID, "method": method}
	if params != nil {
		request["params"] = params
	}
	if err := c.encode.Encode(request); err != nil {
		return benchmarkRPCResponse{}, err
	}
	var response benchmarkRPCResponse
	if err := c.decode.Decode(&response); err != nil {
		return response, err
	}
	if response.Error != nil {
		return response, fmt.Errorf("RPC %s failed: %s", method, response.Error.Message)
	}
	if response.JSONRPC != "2.0" {
		return response, fmt.Errorf("RPC %s version = %q", method, response.JSONRPC)
	}
	return response, nil
}

func benchmarkOutputServerExec(b *testing.B) {
	runtime, err := runtimeWithCloneFixture("memory", nil)
	must(b, err, "create runtime")
	ctx, cancel := context.WithCancel(context.Background())
	socketFile, err := os.CreateTemp("", "vsh-bench-*.sock")
	must(b, err, "create unix socket path")
	socket := socketFile.Name()
	must(b, socketFile.Close(), "close unix socket placeholder")
	must(b, os.Remove(socket), "remove unix socket placeholder")
	b.Cleanup(func() { _ = os.Remove(socket) })
	listener, err := (&net.ListenConfig{}).Listen(ctx, "unix", socket)
	must(b, err, "listen unix socket")
	serverErrors := make(chan error, 1)
	go func() { serverErrors <- server.Serve(ctx, listener, server.Config{Runtime: runtime}) }()
	connection, err := net.DialTimeout("unix", socket, 5*time.Second)
	must(b, err, "dial unix server")
	must(b, connection.SetDeadline(time.Now().Add(time.Hour)), "set server client deadline")
	client := &benchmarkRPCClient{conn: connection, encode: json.NewEncoder(connection), decode: json.NewDecoder(connection)}
	b.Cleanup(func() {
		_ = connection.Close()
		cancel()
		select {
		case err := <-serverErrors:
			if err != nil {
				b.Errorf("server shutdown: %v", err)
			}
		case <-time.After(5 * time.Second):
			b.Error("server shutdown timed out")
		}
	})
	created, err := client.call("session.create", nil)
	must(b, err, "create server session")
	var createdResult struct {
		Session struct {
			ID string `json:"session_id"`
		} `json:"session"`
	}
	must(b, json.Unmarshal(created.Result, &createdResult), "decode server session")
	require(b, createdResult.Session.ID != "", "empty server session ID")
	params := map[string]any{"session_id": createdResult.Session.ID, "script": "echo hi\n"}
	execute := func() (benchmarkRPCResponse, error) { return client.call("session.exec", params) }
	validate := func() {
		response, err := execute()
		must(b, err, "server exec")
		var result struct {
			ExitCode int    `json:"exit_code"`
			Stdout   string `json:"stdout"`
			Stderr   string `json:"stderr"`
		}
		must(b, json.Unmarshal(response.Result, &result), "decode server exec")
		require(b, result.ExitCode == 0 && result.Stderr == "" && result.Stdout == "hi\n", "unexpected server exec result: %#v", result)
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		response, err := execute()
		must(b, err, "server exec")
		var result struct {
			ExitCode int    `json:"exit_code"`
			Stdout   string `json:"stdout"`
			Stderr   string `json:"stderr"`
		}
		must(b, json.Unmarshal(response.Result, &result), "decode server exec")
		require(b, result.ExitCode == 0 && result.Stderr == "" && len(result.Stdout) == len("hi\n"), "unexpected server exec result: %#v", result)
	}
	b.StopTimer()
	validate()
	markValidated(b)
}
