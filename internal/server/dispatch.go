package server

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

const maxUnknownCommandPreview = 128

func (s *Server) dispatch(c *client, args []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply := s.process(c, args)
	if failure, failed := reply.(resp.Error); failed && c.internal {
		slog.Warn("Failed to apply a replicated command", "command", args[0], "error", failure)
	}
	c.send(reply)
	s.serveWaiters()
}

func (s *Server) process(c *client, args []string) resp.Value {
	cmd, err := s.authorize(c, args)
	if err != nil {
		if c.transaction != nil {
			c.transaction.invalid = true
		}
		return errorReply(err)
	}
	call := invocation{command: cmd, args: args[1:]}
	if c.transaction != nil && !cmd.has(runsInsideMulti) {
		c.transaction.queued = append(c.transaction.queued, call)
		return resp.SimpleString("QUEUED")
	}
	reply := s.invoke(c, call)
	if err := s.commitEffects(c, call.command.has(atomicEffects)); err != nil {
		s.fail(err)
		return resp.Error("MISCONF Errors writing to the AOF file: " + err.Error())
	}
	return reply
}

func (s *Server) authorize(c *client, args []string) (command, error) {
	name := strings.ToLower(args[0])
	cmd, exists := commands[name]
	switch {
	case !c.authenticated && !cmd.has(allowedWithoutAuth):
		return command{}, errAuthRequired
	case !exists:
		return command{}, unknownCommand(args)
	case !cmd.accepts(len(args) - 1):
		return command{}, wrongArguments(name)
	case c.subscriptionCount() != 0 && !cmd.has(allowedWhileSubscribed):
		return command{}, resp.Error(fmt.Sprintf("ERR Can't execute '%s': only (P|S)SUBSCRIBE / (P|S)UNSUBSCRIBE / PING / QUIT / RESET are allowed in this context", name))
	case c.transaction != nil && cmd.has(forbiddenInMulti):
		return command{}, resp.Error("ERR Command not allowed inside a transaction")
	case cmd.has(writes) && s.config.IsReplica() && !c.internal:
		return command{}, errReadOnly
	default:
		return cmd, nil
	}
}

func (s *Server) invoke(c *client, call invocation) resp.Value {
	s.keepExpired = c.internal
	defer func() { s.keepExpired = false }()
	reply, err := call.command.handler(s, c, call.args)
	if err != nil {
		return errorReply(err)
	}
	return reply
}

func errorReply(err error) resp.Value {
	var reply resp.Error
	if errors.As(err, &reply) {
		return reply
	}
	return resp.Error("ERR " + err.Error())
}

func unknownCommand(args []string) error {
	if len(args) == 1 {
		return fmt.Errorf("unknown command '%.*s'", maxUnknownCommandPreview, args[0])
	}
	var preview strings.Builder
	for _, arg := range args[1:] {
		if preview.Len() >= maxUnknownCommandPreview {
			break
		}
		fmt.Fprintf(&preview, "'%.*s' ", maxUnknownCommandPreview-preview.Len(), arg)
	}
	return fmt.Errorf("unknown command '%.*s', with args beginning with: %s", maxUnknownCommandPreview, args[0], preview.String())
}
