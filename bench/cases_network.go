package bench

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/veypi/vsh"
	"github.com/veypi/vsh/commands"
	"github.com/veypi/vsh/network"
)

// curlRegistry 返回默认内建命令表加上绑定到 client 的 curl。
func curlRegistry(b *testing.B, client network.Client) *commands.Registry {
	b.Helper()
	registry := vsh.DefaultRegistry()
	must(b, registry.Register(vsh.NewCurl(client)), "register curl")
	return registry
}

type stubNetworkClient struct {
	body   []byte
	stream bool
}

func (c *stubNetworkClient) Do(ctx context.Context, request *network.Request) (*network.Response, error) {
	if request.URL != "https://bench.test/data" {
		return nil, fmt.Errorf("unexpected stub URL %q", request.URL)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	response := &network.Response{StatusCode: 200, Status: "200 OK", Headers: map[string]string{}, URL: request.URL}
	if !c.stream || request.Sink == nil {
		response.Body = c.body
		return response, nil
	}
	if request.OnResponse != nil {
		request.OnResponse(200, "200 OK", response.Headers)
	}
	var written int64
	for offset := 0; offset < len(c.body); {
		end := min(offset+32*1024, len(c.body))
		n, err := request.Sink.Write(c.body[offset:end])
		written += int64(n)
		offset = end
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, io.ErrShortWrite
		}
	}
	response.Streamed = true
	response.BytesWritten = written
	return response, nil
}

func benchmarkNetworkStub(b *testing.B, mode string) {
	body := []byte("fixed-response\n")
	stream := true
	if mode == "large" {
		body = bytes.Repeat([]byte("n"), 1<<20)
	} else if mode == "fixed" {
		stream = false
	}
	client := &stubNetworkClient{body: body, stream: stream}
	runtime, err := vsh.New(
		vsh.WithRegistry(curlRegistry(b, client)),
		vsh.WithLimits(vsh.Limits{MaxStdoutBytes: int64(len(body) + 1)}),
	)
	must(b, err, "create runtime")
	benchmarkWarmSessionScript(b, runtime, "curl -s https://bench.test/data\n", string(body), int64(len(body)))
}

func benchmarkNetworkLoopback(b *testing.B, mode string) {
	body := []byte("loopback\n")
	if mode == "large" {
		body = bytes.Repeat([]byte("l"), 1<<20)
	}
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		writer.Header().Set("Content-Type", "application/octet-stream")
		if mode != "large" {
			_, _ = writer.Write(body)
			return
		}
		for offset := 0; offset < len(body); {
			end := min(offset+32*1024, len(body))
			_, _ = writer.Write(body[offset:end])
			offset = end
			if flusher, ok := writer.(http.Flusher); ok {
				flusher.Flush()
			}
		}
	}))
	b.Cleanup(server.Close)
	allowedPrefix := server.URL + "/"
	if mode == "deny" {
		allowedPrefix = "http://127.0.0.1:1/"
	}
	client, err := network.New(&network.Config{
		AllowedURLPrefixes: []string{allowedPrefix},
		MaxResponseBytes:   int64(len(body) + 1),
		DenyPrivateRanges:  false,
		UseProxy:           false,
		Timeout:            5 * time.Second,
	})
	must(b, err, "create network client")
	runtime, err := vsh.New(
		vsh.WithRegistry(curlRegistry(b, client)),
		vsh.WithLimits(vsh.Limits{MaxStdoutBytes: int64(len(body) + 1)}),
	)
	must(b, err, "create runtime")
	if mode != "deny" {
		benchmarkWarmSessionScript(b, runtime, "curl -s "+server.URL+"/data\n", string(body), int64(len(body)))
		return
	}
	session, err := runtime.NewSession(context.Background())
	must(b, err, "create session")
	ctx := context.Background()
	request := &vsh.ExecutionRequest{Script: "curl " + server.URL + "/data\n"}
	validate := func() {
		result, err := session.Exec(ctx, request)
		must(b, err, "execute denied curl")
		require(b, result != nil && result.ExitCode != 0, "denied curl unexpectedly succeeded: %#v", result)
		require(b, strings.Contains(result.Stderr, "Network access denied"), "denied curl stderr = %q", result.Stderr)
		require(b, requests.Load() == 0, "denied request reached loopback handler")
	}
	validate()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		result, err := session.Exec(ctx, request)
		must(b, err, "execute denied curl")
		require(b, result != nil && result.ExitCode != 0, "denied curl unexpectedly succeeded: %#v", result)
		require(b, strings.Contains(result.Stderr, "Network access denied"), "denied curl stderr = %q", result.Stderr)
	}
	b.StopTimer()
	validate()
	markValidated(b)
}
