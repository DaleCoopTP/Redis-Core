package server

import "github.com/codecrafters-io/redis-starter-go/internal/resp"

type effect struct {
	command    []string
	persistent bool
}

func (s *Server) propagate(command ...string) {
	s.effects = append(s.effects, effect{command: command, persistent: true})
}

func (s *Server) propagateToReplicas(command ...string) {
	s.effects = append(s.effects, effect{command: command})
}

func (s *Server) commitEffects(origin *client, atomic bool) error {
	if len(s.effects) == 0 {
		return nil
	}
	effects := s.effects
	s.effects = nil

	if s.log != nil {
		if data := encodeEffects(effects, atomic, true); len(data) != 0 {
			if err := s.log.Append(data); err != nil {
				return err
			}
		}
	}
	if len(s.replication.replicas) != 0 {
		s.replication.broadcast(encodeEffects(effects, atomic, false))
		if origin != nil {
			origin.lastWriteOffset = s.replication.offset
		}
	}
	return nil
}

func encodeEffects(effects []effect, atomic, persistentOnly bool) []byte {
	var data []byte
	count := 0
	for _, effect := range effects {
		if effect.persistent || !persistentOnly {
			data = resp.AppendCommand(data, effect.command...)
			count++
		}
	}
	if !atomic || count < 2 {
		return data
	}
	wrapped := resp.AppendCommand(nil, "MULTI")
	wrapped = append(wrapped, data...)
	return resp.AppendCommand(wrapped, "EXEC")
}
