package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/codecrafters-io/redis-starter-go/internal/rdb"
	"github.com/codecrafters-io/redis-starter-go/internal/resp"
	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

const (
	masterDialTimeout  = 5 * time.Second
	masterReplyTimeout = 60 * time.Second
	masterRetryDelay   = time.Second
)

type masterLink struct {
	connected bool
	offset    atomic.Int64
}

func (s *Server) followMaster(ctx context.Context) {
	for ctx.Err() == nil {
		err := s.replicate(ctx)
		if ctx.Err() != nil {
			return
		}
		slog.Warn("Lost the connection to the master, retrying", "error", err)
		sleep(ctx, masterRetryDelay)
	}
}

func (s *Server) replicate(ctx context.Context) error {
	dialer := net.Dialer{Timeout: masterDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", s.config.MasterAddress)
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	closeOnCancel := context.AfterFunc(ctx, func() { conn.Close() })
	defer closeOnCancel()

	stream := &masterStream{conn: conn, reader: resp.NewReader(conn)}
	offset, err := stream.handshake(s.config.MasterPassword, s.config.Port)
	if err != nil {
		return err
	}
	snapshot, err := stream.readSnapshot()
	if err != nil {
		return err
	}
	keyspace, err := rdb.Decode(snapshot)
	if err != nil {
		return fmt.Errorf("load snapshot from the master: %w", err)
	}
	if err := s.replaceKeyspace(keyspace); err != nil {
		return err
	}
	defer s.markMasterDisconnected()
	slog.Info("Synchronized with the master", "keys", keyspace.Len())

	s.master.offset.Store(offset)
	go stream.acknowledgePeriodically(ctx, &s.master.offset)
	return s.applyMasterCommands(stream, offset)
}

func (s *Server) replaceKeyspace(keyspace *store.Keyspace) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keyspace = keyspace
	for key := range s.watchers {
		s.markChanged(key)
	}
	for replica := range s.replication.replicas {
		replica.conn.Close()
	}
	s.waiters.signalAll()
	s.serveWaiters()
	s.master.connected = true
	if s.log == nil {
		return nil
	}
	if err := s.log.Rewrite(rdb.Encode(keyspace)); err != nil {
		s.fail(err)
		return err
	}
	return nil
}

func (s *Server) markMasterDisconnected() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.master.connected = false
}

func (s *Server) applyMasterCommands(stream *masterStream, offset int64) error {
	master := newInternalClient()
	start := stream.reader.Consumed()
	for {
		if err := stream.conn.SetReadDeadline(time.Now().Add(masterReplyTimeout)); err != nil {
			return err
		}
		args, err := stream.reader.ReadCommand()
		if err != nil {
			return fmt.Errorf("read command from the master: %w", err)
		}
		if isAckRequest(args) {
			if err := stream.acknowledge(s.master.offset.Load()); err != nil {
				return err
			}
		} else if len(args) != 0 {
			s.dispatch(master, args)
		}
		s.master.offset.Store(offset + stream.reader.Consumed() - start)
	}
}

func isAckRequest(args []string) bool {
	return len(args) == 3 && strings.EqualFold(args[0], "REPLCONF") && strings.EqualFold(args[1], "GETACK")
}

type masterStream struct {
	conn   net.Conn
	reader *resp.Reader
}

func (m *masterStream) handshake(password string, port int) (offset int64, err error) {
	if err := m.conn.SetReadDeadline(time.Now().Add(masterReplyTimeout)); err != nil {
		return 0, err
	}
	if password != "" {
		if err := m.expect("+OK", "AUTH", password); err != nil {
			return 0, err
		}
	}
	if err := m.expect("+PONG", "PING"); err != nil {
		return 0, err
	}
	if err := m.expect("+OK", "REPLCONF", "listening-port", strconv.Itoa(port)); err != nil {
		return 0, err
	}
	if err := m.expect("+OK", "REPLCONF", "capa", "psync2"); err != nil {
		return 0, err
	}
	reply, err := m.request("PSYNC", "?", "-1")
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(reply)
	if len(fields) != 3 || fields[0] != "+FULLRESYNC" {
		return 0, fmt.Errorf("unexpected reply to PSYNC from the master: %q", reply)
	}
	offset, err = strconv.ParseInt(fields[2], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid replication offset from the master: %q", reply)
	}
	return offset, nil
}

func (m *masterStream) expect(expected string, command ...string) error {
	reply, err := m.request(command...)
	if err != nil {
		return err
	}
	if reply != expected {
		return fmt.Errorf("unexpected reply to %s from the master: %q", command[0], reply)
	}
	return nil
}

func (m *masterStream) request(command ...string) (string, error) {
	if err := m.write(command...); err != nil {
		return "", err
	}
	reply, err := m.readNonEmptyLine()
	if err != nil {
		return "", fmt.Errorf("read reply to %s from the master: %w", command[0], err)
	}
	return reply, nil
}

func (m *masterStream) write(command ...string) error {
	if _, err := m.conn.Write(resp.AppendCommand(nil, command...)); err != nil {
		return fmt.Errorf("send %s to the master: %w", command[0], err)
	}
	return nil
}

func (m *masterStream) readNonEmptyLine() (string, error) {
	for {
		line, err := m.reader.ReadLine()
		if err != nil || line != "" {
			return line, err
		}
	}
}

func (m *masterStream) readSnapshot() ([]byte, error) {
	header, err := m.readNonEmptyLine()
	if err != nil {
		return nil, fmt.Errorf("read snapshot header from the master: %w", err)
	}
	if err := m.conn.SetReadDeadline(time.Time{}); err != nil {
		return nil, err
	}
	rawSize, found := strings.CutPrefix(header, "$")
	size, err := strconv.ParseInt(rawSize, 10, 64)
	if !found || err != nil || size < 0 {
		return nil, fmt.Errorf("invalid snapshot header from the master: %q", header)
	}
	snapshot, err := m.reader.ReadPayload(size)
	if err != nil {
		return nil, fmt.Errorf("read snapshot from the master: %w", err)
	}
	return snapshot, nil
}

func (m *masterStream) acknowledge(offset int64) error {
	return m.write("REPLCONF", "ACK", strconv.FormatInt(offset, 10))
}

func (m *masterStream) acknowledgePeriodically(ctx context.Context, offset *atomic.Int64) {
	for {
		sleep(ctx, replicationHeartbeat)
		if ctx.Err() != nil || errors.Is(m.acknowledge(offset.Load()), net.ErrClosed) {
			return
		}
	}
}
