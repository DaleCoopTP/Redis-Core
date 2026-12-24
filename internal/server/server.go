package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/codecrafters-io/redis-starter-go/internal/aof"
	"github.com/codecrafters-io/redis-starter-go/internal/config"
	"github.com/codecrafters-io/redis-starter-go/internal/rdb"
	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

const (
	maintenanceInterval = time.Second
	acceptRetryDelay    = 100 * time.Millisecond
)

type Server struct {
	config config.Config
	fatal  chan error
	conns  sync.WaitGroup

	mu          sync.Mutex
	keyspace    *store.Keyspace
	keepExpired bool
	log         *aof.Log
	effects     []effect
	waiters     waitQueue
	watchers    registry
	channels    registry
	patterns    registry
	user        user
	replication replication
	master      masterLink
}

func New(cfg config.Config) (*Server, error) {
	replicationID, err := newReplicationID()
	if err != nil {
		return nil, err
	}
	s := &Server{
		config:      cfg,
		fatal:       make(chan error, 1),
		keyspace:    store.NewKeyspace(),
		waiters:     newWaitQueue(),
		watchers:    make(registry),
		channels:    make(registry),
		patterns:    make(registry),
		user:        newUser(cfg.Password),
		replication: newReplication(replicationID),
	}
	if cfg.AppendOnly {
		err = s.openLog()
	} else if cfg.DBFilename != "" {
		err = s.loadDump(filepath.Join(cfg.Dir, cfg.DBFilename))
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}

func newReplicationID() (string, error) {
	id := make([]byte, 20)
	if _, err := rand.Read(id); err != nil {
		return "", fmt.Errorf("generate replication ID: %w", err)
	}
	return hex.EncodeToString(id), nil
}

func (s *Server) loadDump(path string) error {
	contents, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read RDB file: %w", err)
	}
	keyspace, err := rdb.Decode(contents)
	if err != nil {
		return fmt.Errorf("load RDB file %s: %w", path, err)
	}
	s.keyspace = keyspace
	return nil
}

func (s *Server) openLog() error {
	directory := filepath.Join(s.config.Dir, s.config.AppendDirName)
	log, err := aof.Open(directory, s.config.AppendFilename, s.config.AppendFsync == config.FsyncAlways)
	if err != nil {
		return err
	}
	if err := log.Replay(&logReplay{server: s, client: newInternalClient()}); err != nil {
		return errors.Join(err, log.Close())
	}
	s.log = log
	return nil
}

func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopListening := context.AfterFunc(ctx, func() { listener.Close() })
	defer stopListening()

	var background sync.WaitGroup
	background.Go(func() { s.maintain(ctx) })
	if s.config.IsReplica() {
		background.Go(func() { s.followMaster(ctx) })
	}
	accepted := make(chan struct{})
	go func() {
		defer close(accepted)
		s.acceptConnections(ctx, listener)
	}()

	var err error
	select {
	case <-ctx.Done():
	case err = <-s.fatal:
	}
	cancel()
	<-accepted
	background.Wait()
	s.conns.Wait()
	if s.log != nil {
		err = errors.Join(err, s.log.Close())
	}
	return err
}

func (s *Server) acceptConnections(ctx context.Context, listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if ctx.Err() != nil {
			if err == nil {
				conn.Close()
			}
			return
		}
		if err != nil {
			slog.Error("Failed to accept a connection", "error", err)
			sleep(ctx, acceptRetryDelay)
			continue
		}
		s.conns.Go(func() { s.serveConnection(ctx, conn) })
	}
}

func (s *Server) maintain(ctx context.Context) {
	ticker := time.NewTicker(maintenanceInterval)
	defer ticker.Stop()
	lastPing := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.removeExpired(now)
			if now.Sub(lastPing) >= replicationHeartbeat {
				s.pingReplicas()
				lastPing = now
			}
			if s.config.AppendFsync == config.FsyncEverySecond {
				s.syncLog()
			}
		}
	}
}

func (s *Server) syncLog() {
	if s.log == nil {
		return
	}
	if err := s.log.Sync(); err != nil {
		s.fail(err)
	}
}

func (s *Server) fail(err error) {
	select {
	case s.fatal <- err:
	default:
	}
}

func sleep(ctx context.Context, duration time.Duration) {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
