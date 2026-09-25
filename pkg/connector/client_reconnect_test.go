package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/util/exsync"
	"go.uber.org/zap"
	"maunium.net/go/mautrix/bridgev2"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) count(msg string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, line := range strings.Split(b.buf.String(), "\n") {
		var entry struct {
			Message string `json:"message"`
		}
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Message == msg {
			n++
		}
	}
	return n
}

func (b *syncBuffer) waitFor(t *testing.T, msg string, n int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for b.count(msg) < n {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d x %q, log:\n%s", n, msg, b.buf.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// newDeadClient returns a client whose gotd client has already run once, so the
// next Run fails immediately with "client already closed" (a non-auth error).
// Fresh clients dial a refused SOCKS5 proxy, so nothing reaches Telegram.
func newDeadClient(t *testing.T) *TelegramClient {
	resolver, err := GetProxyResolver(ProxyConfig{Type: "socks5", Address: "127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	tc := &TelegramClient{
		main: &TelegramConnector{Config: TelegramConfig{
			APIID:   1,
			APIHash: "x",
		}},
		userLogin:         &bridgev2.UserLogin{},
		metadata:          &UserLoginMetadata{Session: UserLoginSession{AuthKey: make([]byte, 256)}},
		resolver:          &proxyResolver{static: resolver},
		zaplog:            zap.NewNop(),
		clientDone:        exsync.NewEvent(),
		clientInitialized: exsync.NewEvent(),
	}
	tc.initGotdClient()
	closed, cancel := context.WithCancel(context.Background())
	cancel()
	_ = tc.client.Run(closed, func(ctx context.Context) error { return nil })
	return tc
}

func disconnectWithin(t *testing.T, tc *TelegramClient, timeout time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		tc.Disconnect()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		t.Fatal("Disconnect deadlocked")
	}
}

func TestReconnectAfterClientError(t *testing.T) {
	logs := &syncBuffer{}
	ctx := zerolog.New(logs).WithContext(context.Background())
	tc := newDeadClient(t)
	oldClient := tc.client

	tc.Connect(ctx)
	logs.waitFor(t, "Client exited with error", 1, 5*time.Second)
	if tc.IsLoggedIn() {
		t.Fatal("IsLoggedIn should be false while waiting to reconnect")
	}
	logs.waitFor(t, "Reconnecting client", 1, reconnectMinBackoff+5*time.Second)

	tc.mu.Lock()
	newClient := tc.client
	tc.mu.Unlock()
	if newClient == oldClient {
		t.Fatal("gotd client was not recreated")
	}
	if tc.clientDone.IsSet() {
		t.Fatal("clientDone should be cleared for the new run")
	}

	disconnectWithin(t, tc, 10*time.Second)
	if !tc.clientDone.IsSet() {
		t.Fatal("clientDone should be set after Disconnect")
	}
	time.Sleep(reconnectMinBackoff*2 + time.Second)
	if n := logs.count("Reconnecting client after backoff"); n != 1 {
		t.Fatalf("expected no retries after Disconnect, got %d backoffs", n)
	}
}

func TestDisconnectDuringReconnectBackoff(t *testing.T) {
	logs := &syncBuffer{}
	ctx := zerolog.New(logs).WithContext(context.Background())
	tc := newDeadClient(t)
	oldClient := tc.client

	tc.Connect(ctx)
	logs.waitFor(t, "Reconnecting client after backoff", 1, 5*time.Second)
	disconnectWithin(t, tc, 2*time.Second)
	logs.waitFor(t, "Reconnect cancelled", 1, 2*time.Second)

	time.Sleep(reconnectMinBackoff + time.Second)
	if n := logs.count("Reconnecting client"); n != 0 {
		t.Fatalf("reconnected after Disconnect (%d times)", n)
	}
	if tc.client != oldClient {
		t.Fatal("client was recreated after Disconnect")
	}
}
