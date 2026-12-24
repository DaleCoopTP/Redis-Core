package server

import (
	"errors"
	"fmt"
	"strings"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

const errWrongPassword = resp.Error("WRONGPASS invalid username-password pair or user is disabled.")

func (s *Server) auth(c *client, args []string) (resp.Value, error) {
	username, password := defaultUsername, args[len(args)-1]
	if len(args) == 2 {
		username = args[0]
	} else if s.user.noPassword {
		return nil, resp.Error("ERR AUTH <password> called without any password configured for the default user. Are you sure your configuration is correct?")
	}
	if username != defaultUsername || !s.user.accepts(password) {
		return nil, errWrongPassword
	}
	c.authenticated = true
	return resp.OK, nil
}

func (s *Server) acl(_ *client, args []string) (resp.Value, error) {
	subcommand, args := args[0], args[1:]
	switch strings.ToLower(subcommand) {
	case "whoami":
		if len(args) != 0 {
			return nil, wrongArguments("acl|whoami")
		}
		return resp.BulkString(defaultUsername), nil
	case "getuser":
		if len(args) != 1 {
			return nil, wrongArguments("acl|getuser")
		}
		return s.describeUser(args[0]), nil
	case "setuser":
		if len(args) == 0 {
			return nil, wrongArguments("acl|setuser")
		}
		return s.updateUser(args[0], args[1:])
	default:
		return nil, unknownSubcommand(subcommand, "ACL")
	}
}

func (s *Server) describeUser(username string) resp.Value {
	if username != defaultUsername {
		return resp.NullBulkString
	}
	return resp.Array{
		resp.BulkString("flags"), resp.BulkStrings(s.user.flags()...),
		resp.BulkString("passwords"), resp.BulkStrings(s.user.passwordHashes...),
	}
}

func (s *Server) updateUser(username string, rules []string) (resp.Value, error) {
	if username != defaultUsername {
		return nil, errors.New("only the 'default' user is supported")
	}
	updated := s.user
	for _, rule := range rules {
		var ok bool
		if updated, ok = updated.withRule(rule); !ok {
			return nil, resp.Error(fmt.Sprintf("ERR Error in ACL SETUSER modifier '%s': Syntax error", rule))
		}
	}
	s.user = updated
	return resp.OK, nil
}
