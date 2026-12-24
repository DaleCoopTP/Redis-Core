package server

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/codecrafters-io/redis-starter-go/internal/rdb"
	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

const replicationHeartbeat = 10 * time.Second

type replicaLink struct {
	acknowledged int64
}

type replication struct {
	id       string
	offset   int64
	replicas map[*client]struct{}
}

func newReplication(id string) replication {
	return replication{id: id, replicas: make(map[*client]struct{})}
}

func (r *replication) broadcast(data []byte) {
	for replica := range r.replicas {
		replica.output.enqueue(data)
	}
	r.offset += int64(len(data))
}

func (r *replication) acknowledgedCount(target int64) int {
	count := 0
	for replica := range r.replicas {
		if replica.replica.acknowledged >= target {
			count++
		}
	}
	return count
}

func (s *Server) replconf(c *client, args []string) (resp.Value, error) {
	if len(args)%2 != 0 {
		return nil, errSyntax
	}
	if len(args) != 2 || !strings.EqualFold(args[0], "ACK") {
		return resp.OK, nil
	}
	offset, err := strconv.ParseInt(args[1], 10, 64)
	if err == nil && c.replica != nil {
		c.replica.acknowledged = max(c.replica.acknowledged, offset)
		s.waiters.signal(replicaAcknowledged{})
	}
	return nil, nil
}

func (s *Server) psync(c *client, _ []string) (resp.Value, error) {
	snapshot := rdb.Encode(s.keyspace)
	c.send(resp.SimpleString(fmt.Sprintf("FULLRESYNC %s %d", s.replication.id, s.replication.offset)))
	c.output.enqueue(append(fmt.Appendf(nil, "$%d\r\n", len(snapshot)), snapshot...))
	c.replica = &replicaLink{acknowledged: s.replication.offset}
	s.replication.replicas[c] = struct{}{}
	s.waiters.signal(replicaAcknowledged{})
	return nil, nil
}

func (s *Server) detachReplica(c *client) {
	delete(s.replication.replicas, c)
}

func (s *Server) pingReplicas() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.replication.replicas) != 0 && !s.config.IsReplica() {
		s.replication.broadcast(resp.AppendCommand(nil, "PING"))
	}
}

func (s *Server) wait(c *client, args []string) (resp.Value, error) {
	if s.config.IsReplica() {
		return nil, errors.New("WAIT cannot be used with replica instances")
	}
	required, err := parseInteger(args[0])
	if err != nil {
		return nil, err
	}
	timeout, err := parseMillisecondsTimeout(args[1])
	if err != nil {
		return nil, err
	}
	target := c.lastWriteOffset
	if count := s.replication.acknowledgedCount(target); int64(count) >= required {
		return resp.Integer(count), nil
	}
	if !c.executing {
		s.replication.broadcast(resp.AppendCommand(nil, "REPLCONF", "GETACK", "*"))
	}
	return s.block(&waiter{
		client:  c,
		topics:  []topic{replicaAcknowledged{}},
		timeout: timeout,
		attempt: func() (resp.Value, bool) {
			count := s.replication.acknowledgedCount(target)
			return resp.Integer(count), int64(count) >= required
		},
		expire: func() resp.Value { return resp.Integer(s.replication.acknowledgedCount(target)) },
	}), nil
}

func (s *Server) replicationInfo() string {
	var info strings.Builder
	line := func(name string, value any) { fmt.Fprintf(&info, "%s:%v\r\n", name, value) }
	info.WriteString("# Replication\r\n")
	if s.config.IsReplica() {
		status := "down"
		if s.master.connected {
			status = "up"
		}
		line("role", "slave")
		line("master_link_status", status)
		line("slave_repl_offset", s.master.offset.Load())
	} else {
		line("role", "master")
	}
	line("connected_slaves", len(s.replication.replicas))
	line("master_replid", s.replication.id)
	line("master_repl_offset", s.replication.offset)
	return info.String()
}
