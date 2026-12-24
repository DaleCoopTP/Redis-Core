package server

import (
	"maps"
	"slices"

	"github.com/codecrafters-io/redis-starter-go/internal/glob"
	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

func (s *Server) subscribe(c *client, args []string) (resp.Value, error) {
	return addSubscriptions(c, "subscribe", args, c.channels, s.channels), nil
}

func (s *Server) psubscribe(c *client, args []string) (resp.Value, error) {
	return addSubscriptions(c, "psubscribe", args, c.patterns, s.patterns), nil
}

func (s *Server) unsubscribe(c *client, args []string) (resp.Value, error) {
	return removeSubscriptions(c, "unsubscribe", args, c.channels, s.channels), nil
}

func (s *Server) punsubscribe(c *client, args []string) (resp.Value, error) {
	return removeSubscriptions(c, "punsubscribe", args, c.patterns, s.patterns), nil
}

func addSubscriptions(c *client, kind string, names []string, own map[string]struct{}, subscribers registry) resp.Value {
	var reply resp.Sequence
	for _, name := range names {
		own[name] = struct{}{}
		subscribers.add(name, c)
		reply = append(reply, subscriptionReply(c, kind, resp.BulkString(name)))
	}
	return reply
}

func removeSubscriptions(c *client, kind string, names []string, own map[string]struct{}, subscribers registry) resp.Value {
	if len(names) == 0 {
		names = slices.Sorted(maps.Keys(own))
	}
	if len(names) == 0 {
		return subscriptionReply(c, kind, resp.NullBulkString)
	}
	var reply resp.Sequence
	for _, name := range names {
		delete(own, name)
		subscribers.remove(name, c)
		reply = append(reply, subscriptionReply(c, kind, resp.BulkString(name)))
	}
	return reply
}

func subscriptionReply(c *client, kind string, name resp.Value) resp.Value {
	return resp.Array{resp.BulkString(kind), name, resp.Integer(c.subscriptionCount())}
}

func (s *Server) publish(_ *client, args []string) (resp.Value, error) {
	channel, message := args[0], args[1]
	receivers := 0
	for subscriber := range s.channels[channel] {
		subscriber.send(resp.BulkStrings("message", channel, message))
		receivers++
	}
	for pattern, subscribers := range s.patterns {
		if !glob.Match(pattern, channel) {
			continue
		}
		for subscriber := range subscribers {
			subscriber.send(resp.BulkStrings("pmessage", pattern, channel, message))
			receivers++
		}
	}
	s.propagateToReplicas("PUBLISH", channel, message)
	return resp.Integer(receivers), nil
}

func (s *Server) unsubscribeAll(c *client) {
	for channel := range c.channels {
		s.channels.remove(channel, c)
	}
	for pattern := range c.patterns {
		s.patterns.remove(pattern, c)
	}
}
