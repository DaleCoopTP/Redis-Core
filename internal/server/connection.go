package server

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

const pipelineSize = 16

func (s *Server) serveConnection(ctx context.Context, conn net.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopReading := context.AfterFunc(ctx, func() { _ = conn.SetReadDeadline(time.Unix(1, 0)) })
	defer stopReading()

	c := s.connect(conn, ctx.Done())
	defer s.disconnect(c)

	commands := make(chan []string, pipelineSize)
	var readErr error
	go func() {
		defer close(commands)
		defer cancel()
		readErr = readCommands(ctx, conn, commands)
	}()
	for args := range commands {
		s.dispatch(c, args)
		s.awaitUnblock(ctx, c)
		if c.quitting {
			return
		}
	}
	var protocolErr resp.ProtocolError
	if errors.As(readErr, &protocolErr) {
		c.send(resp.Error("ERR " + protocolErr.Error()))
	}
}

func readCommands(ctx context.Context, conn net.Conn, commands chan<- []string) error {
	reader := resp.NewReader(conn)
	for {
		args, err := reader.ReadCommand()
		if err != nil {
			return err
		}
		if len(args) == 0 {
			continue
		}
		select {
		case commands <- args:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (s *Server) connect(conn net.Conn, gone <-chan struct{}) *client {
	c := newClient(conn, gone)
	s.mu.Lock()
	defer s.mu.Unlock()
	c.authenticated = !s.user.requiresPassword()
	return c
}

func (s *Server) disconnect(c *client) {
	s.mu.Lock()
	s.unwatchAll(c)
	s.unsubscribeAll(c)
	s.detachReplica(c)
	s.mu.Unlock()
	c.output.close()
}
