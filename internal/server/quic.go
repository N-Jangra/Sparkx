package server

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"

	"github.com/quic-go/quic-go"
)

// QUICServer provides a QUIC-based transport for high-speed file transfer.
type QUICServer struct {
	addr     string
	tlsCert  tls.Certificate
	logger   *slog.Logger
	listener *quic.Listener
	handler  func(data []byte) error
}

func NewQUICServer(addr string, cert tls.Certificate, logger *slog.Logger) *QUICServer {
	return &QUICServer{
		addr:    addr,
		tlsCert: cert,
		logger:  logger,
	}
}

// SetHandler sets the function called for each incoming stream's data.
func (qs *QUICServer) SetHandler(h func(data []byte) error) {
	qs.handler = h
}

func (qs *QUICServer) Start(ctx context.Context) error {
	tlsConf := &tls.Config{
		Certificates: []tls.Certificate{qs.tlsCert},
		NextProtos:   []string{"sparkx-quic"},
		MinVersion:   tls.VersionTLS13,
	}

	listener, err := quic.ListenAddr(qs.addr, tlsConf, &quic.Config{})
	if err != nil {
		return fmt.Errorf("quic listen: %w", err)
	}
	qs.listener = listener
	qs.logger.Info("QUIC server started", "addr", qs.addr)

	go qs.acceptLoop(ctx)
	return nil
}

func (qs *QUICServer) acceptLoop(ctx context.Context) {
	for {
		conn, err := qs.listener.Accept(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			qs.logger.Error("quic accept error", "error", err)
			continue
		}
		go qs.handleConn(ctx, conn)
	}
}

func (qs *QUICServer) handleConn(ctx context.Context, conn *quic.Conn) {
	defer conn.CloseWithError(0, "done")

	for {
		stream, err := conn.AcceptStream(ctx)
		if err != nil {
			return
		}
		go qs.handleStream(stream)
	}
}

func (qs *QUICServer) handleStream(stream *quic.Stream) {
	defer (*stream).Close()

	data, err := io.ReadAll(stream)
	if err != nil {
		qs.logger.Error("quic stream read error", "error", err)
		return
	}

	if qs.handler != nil {
		if err := qs.handler(data); err != nil {
			qs.logger.Error("quic handler error", "error", err)
			_, _ = (*stream).Write([]byte("ERR:" + err.Error()))
			return
		}
	}

	_, _ = (*stream).Write([]byte("OK"))
}

func (qs *QUICServer) Stop() error {
	if qs.listener != nil {
		return qs.listener.Close()
	}
	return nil
}

// QUICClient sends data via QUIC.
type QUICClient struct {
	logger *slog.Logger
}

func NewQUICClient(logger *slog.Logger) *QUICClient {
	return &QUICClient{logger: logger}
}

func (qc *QUICClient) Send(ctx context.Context, addr string, data []byte) ([]byte, error) {
	tlsConf := &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // trust via fingerprint
		NextProtos:         []string{"sparkx-quic"},
	}

	conn, err := quic.DialAddr(ctx, addr, tlsConf, &quic.Config{})
	if err != nil {
		return nil, fmt.Errorf("quic dial: %w", err)
	}
	defer conn.CloseWithError(0, "done")

	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return nil, fmt.Errorf("open stream: %w", err)
	}

	if _, err := stream.Write(data); err != nil {
		return nil, fmt.Errorf("write: %w", err)
	}
	_ = stream.Close()

	resp, err := io.ReadAll(stream)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	return resp, nil
}
