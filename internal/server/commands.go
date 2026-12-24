package server

import "github.com/DaleCoopTP/Redis-Core/internal/resp"

type handler func(s *Server, c *client, args []string) (resp.Value, error)

type commandFlags uint8

const (
	writes commandFlags = 1 << iota
	allowedWithoutAuth
	allowedWhileSubscribed
	runsInsideMulti
	forbiddenInMulti
	atomicEffects
)

const unlimited = -1

type command struct {
	handler handler
	minArgs int
	maxArgs int
	flags   commandFlags
}

type invocation struct {
	command command
	args    []string
}

func (c command) has(flag commandFlags) bool {
	return c.flags&flag != 0
}

func (c command) accepts(argCount int) bool {
	return argCount >= c.minArgs && (c.maxArgs == unlimited || argCount <= c.maxArgs)
}

var commands = map[string]command{
	"ping":   {(*Server).ping, 0, 1, allowedWhileSubscribed},
	"echo":   {(*Server).echo, 1, 1, 0},
	"quit":   {(*Server).quit, 0, unlimited, allowedWithoutAuth | allowedWhileSubscribed | runsInsideMulti},
	"select": {(*Server).selectDatabase, 1, 1, 0},
	"info":   {(*Server).info, 0, unlimited, 0},
	"config": {(*Server).configCommand, 1, unlimited, 0},
	"auth":   {(*Server).auth, 1, 2, allowedWithoutAuth},
	"acl":    {(*Server).acl, 1, unlimited, 0},

	"del":  {(*Server).del, 1, unlimited, writes},
	"keys": {(*Server).keys, 1, 1, 0},
	"type": {(*Server).typeOf, 1, 1, 0},

	"expire":    {(*Server).expire, 2, unlimited, writes},
	"pexpireat": {(*Server).pexpireat, 2, unlimited, writes},
	"ttl":       {(*Server).ttl, 1, 1, 0},

	"get":    {(*Server).get, 1, 1, 0},
	"set":    {(*Server).set, 2, unlimited, writes},
	"incr":   {(*Server).incr, 1, 1, writes},
	"strlen": {(*Server).strlen, 1, 1, 0},

	"setbit":   {(*Server).setBit, 3, 3, writes},
	"getbit":   {(*Server).getBit, 2, 2, 0},
	"bitcount": {(*Server).bitCount, 1, unlimited, 0},
	"bitop":    {(*Server).bitOp, 3, unlimited, writes},

	"rpush":  {(*Server).rpush, 2, unlimited, writes},
	"lpush":  {(*Server).lpush, 2, unlimited, writes},
	"lpop":   {(*Server).lpop, 1, 2, writes},
	"blpop":  {(*Server).blpop, 2, unlimited, writes},
	"llen":   {(*Server).llen, 1, 1, 0},
	"lrange": {(*Server).lrange, 3, 3, 0},

	"xadd":   {(*Server).xadd, 4, unlimited, writes},
	"xrange": {(*Server).xrange, 3, unlimited, 0},
	"xread":  {(*Server).xread, 3, unlimited, 0},

	"zadd":   {(*Server).zadd, 3, unlimited, writes},
	"zrem":   {(*Server).zrem, 2, unlimited, writes},
	"zrank":  {(*Server).zrank, 2, 2, 0},
	"zrange": {(*Server).zrange, 3, unlimited, 0},
	"zcard":  {(*Server).zcard, 1, 1, 0},
	"zscore": {(*Server).zscore, 2, 2, 0},

	"geoadd":    {(*Server).geoAdd, 4, unlimited, writes},
	"geopos":    {(*Server).geoPos, 1, unlimited, 0},
	"geodist":   {(*Server).geoDist, 3, 4, 0},
	"geosearch": {(*Server).geoSearch, 6, unlimited, 0},

	"multi":   {(*Server).multi, 0, 0, runsInsideMulti},
	"exec":    {(*Server).exec, 0, 0, runsInsideMulti | atomicEffects},
	"discard": {(*Server).discard, 0, 0, runsInsideMulti},
	"watch":   {(*Server).watch, 1, unlimited, runsInsideMulti},
	"unwatch": {(*Server).unwatch, 0, 0, 0},

	"subscribe":    {(*Server).subscribe, 1, unlimited, allowedWhileSubscribed},
	"unsubscribe":  {(*Server).unsubscribe, 0, unlimited, allowedWhileSubscribed},
	"psubscribe":   {(*Server).psubscribe, 1, unlimited, allowedWhileSubscribed},
	"punsubscribe": {(*Server).punsubscribe, 0, unlimited, allowedWhileSubscribed},
	"publish":      {(*Server).publish, 2, 2, 0},

	"replconf": {(*Server).replconf, 0, unlimited, forbiddenInMulti},
	"psync":    {(*Server).psync, 2, unlimited, forbiddenInMulti},
	"wait":     {(*Server).wait, 2, 2, 0},
}
