package server

import (
	"log/slog"
	"strings"

	"github.com/codecrafters-io/redis-starter-go/internal/rdb"
	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

type logReplay struct {
	server *Server
	client *client
}

func (r *logReplay) LoadSnapshot(snapshot []byte) error {
	keyspace, err := rdb.Decode(snapshot)
	if err != nil {
		return err
	}
	r.server.keyspace = keyspace
	return nil
}

func (r *logReplay) Apply(command []string) {
	reply := r.server.process(r.client, command)
	if failure, failed := reply.(resp.Error); failed {
		slog.Warn("Skipped a command from the AOF file", "command", strings.ToUpper(command[0]), "error", failure)
	}
}
