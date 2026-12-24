package server

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/codecrafters-io/redis-starter-go/internal/glob"
	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

func (s *Server) ping(c *client, args []string) (resp.Value, error) {
	message := strings.Join(args, "")
	switch {
	case c.subscriptionCount() != 0:
		return resp.BulkStrings("pong", message), nil
	case len(args) != 0:
		return resp.BulkString(message), nil
	default:
		return resp.SimpleString("PONG"), nil
	}
}

func (s *Server) echo(_ *client, args []string) (resp.Value, error) {
	return resp.BulkString(args[0]), nil
}

func (s *Server) quit(c *client, _ []string) (resp.Value, error) {
	c.quitting = true
	return resp.OK, nil
}

func (s *Server) selectDatabase(_ *client, args []string) (resp.Value, error) {
	index, err := parseInteger(args[0])
	if err != nil {
		return nil, err
	}
	if index != 0 {
		return nil, errors.New("DB index is out of range")
	}
	return resp.OK, nil
}

func (s *Server) info(_ *client, args []string) (resp.Value, error) {
	includesReplication := len(args) == 0 || slices.ContainsFunc(args, func(section string) bool {
		return slices.Contains([]string{"replication", "default", "all", "everything"}, strings.ToLower(section))
	})
	if !includesReplication {
		return resp.BulkString(""), nil
	}
	return resp.BulkString(s.replicationInfo()), nil
}

func (s *Server) configCommand(_ *client, args []string) (resp.Value, error) {
	if !strings.EqualFold(args[0], "GET") {
		return nil, unknownSubcommand(args[0], "CONFIG")
	}
	patterns := args[1:]
	if len(patterns) == 0 {
		return nil, wrongArguments("config|get")
	}
	var found []string
	for _, parameter := range s.config.Parameters() {
		if slices.ContainsFunc(patterns, func(pattern string) bool {
			return glob.Match(strings.ToLower(pattern), parameter.Name)
		}) {
			found = append(found, parameter.Name, parameter.Value)
		}
	}
	return resp.BulkStrings(found...), nil
}

func unknownSubcommand(subcommand, command string) error {
	return resp.Error(fmt.Sprintf("ERR unknown subcommand '%.128s'. Try %s HELP.", subcommand, command))
}
