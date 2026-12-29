package sip

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestStreamReaderPeerReset resets a real connection under each stream reader.
// A peer that hangs up abruptly is no fault of ours, so nothing may be logged
// above debug, neither for the read nor for the close that follows it.
func TestStreamReaderPeerReset(t *testing.T) {
	certServer := httptest.NewTLSServer(nil)
	certServer.Close()

	for _, network := range []string{"tcp", "tls", "ws", "wss"} {
		t.Run(network, func(t *testing.T) {
			var logs bytes.Buffer
			layer := NewTransportLayer(net.DefaultResolver, NewParser(), nil,
				WithTransportLayerLogger(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))))

			listener, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)
			defer listener.Close()

			raw, err := net.Dial("tcp", listener.Addr().String())
			require.NoError(t, err)
			defer raw.Close()
			server, err := listener.Accept()
			require.NoError(t, err)
			defer server.Close()

			if network == "tls" || network == "wss" {
				serverTLS := tls.Server(server, certServer.TLS)
				handshake := make(chan error, 1)
				go func() { handshake <- serverTLS.Handshake() }()
				require.NoError(t, tls.Client(raw, &tls.Config{InsecureSkipVerify: true}).HandshakeContext(context.Background()))
				require.NoError(t, <-handshake)
				server = serverTLS
			}

			done := make(chan struct{})
			go func() {
				defer close(done)
				readStream(layer, network, server)
			}()

			require.NoError(t, raw.(*net.TCPConn).SetLinger(0))
			require.NoError(t, raw.Close())

			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("reader did not stop after the reset")
			}
			require.Contains(t, logs.String(), "connection reset by peer")
			require.NotContains(t, logs.String(), "level=WARN")
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}

type failingStream struct {
	*poolCleanupStream
}

func (failingStream) Read([]byte) (int, error) { return 0, errors.New("read failed") }
func (failingStream) Close() error             { return errors.New("close failed") }

func TestStreamReaderLogsOtherFailures(t *testing.T) {
	for _, network := range []string{"tcp", "ws"} {
		t.Run(network, func(t *testing.T) {
			var logs bytes.Buffer
			layer := NewTransportLayer(net.DefaultResolver, NewParser(), nil,
				WithTransportLayerLogger(slog.New(slog.NewTextHandler(&logs, nil))))

			readStream(layer, network, failingStream{newPoolCleanupStream()})

			require.Regexp(t, `level=ERROR .*error="read failed"`, logs.String())
			require.Regexp(t, `level=WARN .*error="close failed"`, logs.String())
		})
	}
}

// readStream runs the network's reader on conn until it stops.
func readStream(layer *TransportLayer, network string, conn net.Conn) {
	switch network {
	case "tcp":
		layer.tcp.readConnection(layer.tcp.newConnection(conn, 2), "local", "remote", nil)
	case "tls":
		layer.tls.readConnection(layer.tls.newConnection(conn, 2), "local", "remote", nil)
	case "ws":
		layer.ws.readConnection(layer.ws.newConnection(conn, 2, false), "local", "remote", nil)
	case "wss":
		layer.wss.readConnection(layer.wss.newConnection(conn, 2, false), "local", "remote", nil)
	}
}
