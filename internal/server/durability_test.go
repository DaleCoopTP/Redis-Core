package server

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DaleCoopTP/Redis-Core/internal/rdb"
	"github.com/DaleCoopTP/Redis-Core/internal/store"
)

const populate = `
	SET s v => +OK
	RPUSH l a b c => :3
	LPOP l => a
	XADD x 1-1 f v => 1-1
	ZADD z 1.5 m => :1
	EXPIRE z 1000 => :1
	MULTI => +OK
	SET n 1 => +QUEUED
	INCR n => +QUEUED
	EXEC => [+OK :2]`

const verify = `
	GET s => v
	LRANGE l 0 -1 => [b c]
	XRANGE x - + => [[1-1 [f v]]]
	ZSCORE z m => 1.5
	GET n => 2`

func TestAppendOnlyFileSurvivesRestart(t *testing.T) {
	cfg := defaultConfig(t)
	cfg.AppendOnly = true
	address, stop := startServer(t, cfg)
	client := dial(t, address)
	client.run(populate)
	client.run(`
		SET counter 5 PX 100 => +OK
		INCR counter => :6`)
	time.Sleep(150 * time.Millisecond)
	client.expect(":1", "INCR", "counter")
	stop()

	contents, err := os.ReadFile(filepath.Join(cfg.Dir, "appendonlydir", "appendonly.aof.1.incr.aof"))
	if err != nil || !strings.Contains(string(contents), "MULTI") || !strings.Contains(string(contents), "EXEC") {
		t.Errorf("transaction was not logged as a unit: %v", err)
	}
	address, _ = startServer(t, cfg)
	client = dial(t, address)
	client.run(verify)
	client.expectTTL("z", 1000)
	client.expect("1", "GET", "counter")
}

func TestLoadDump(t *testing.T) {
	keyspace := store.NewKeyspace()
	keyspace.Set("k", store.String("v"))
	keyspace.Set("expired", store.String("v"))
	keyspace.SetExpiration("expired", time.Now().Add(-time.Hour))
	cfg := defaultConfig(t)
	cfg.DBFilename = "dump.rdb"
	if err := os.WriteFile(filepath.Join(cfg.Dir, cfg.DBFilename), rdb.Encode(keyspace), 0o644); err != nil {
		t.Fatal(err)
	}
	address, _ := startServer(t, cfg)
	dial(t, address).run(`
		KEYS * => [k]
		GET k => v
		GET expired => nil`)
}

func TestReplication(t *testing.T) {
	masterAddress, _ := startServer(t, defaultConfig(t))
	master := dial(t, masterAddress)
	master.expect("+OK", "SET", "before", "1")
	master.run(populate)

	replicaConfig := replicaOf(t, masterAddress)
	replicaConfig.AppendOnly = true
	replicaAddress, stopReplica := startServer(t, replicaConfig)
	waitForReplicas(t, master, 1)
	replica := dial(t, replicaAddress)
	replica.run(verify)
	replica.expectTTL("z", 1000)
	replica.expect("1", "GET", "before")
	replica.expect("-READONLY You can't write against a read only replica.", "SET", "k", "v")

	master.run(`
		MULTI => +OK
		SET after 1 => +QUEUED
		INCR after => +QUEUED
		EXEC => [+OK :2]
		SET deadline v => +OK
		EXPIRE deadline 1000 => :1
		SET dropped v => +OK
		EXPIRE dropped 0 => :1
		SET temporary v PX 50 => +OK
		WAIT 1 5000 => :1
		WAIT 2 50 => :1`)
	replica.expect("2", "GET", "after")
	replica.expectTTL("deadline", 1000)
	replica.expect("nil", "GET", "dropped")
	replica.expect("-READONLY You can't write against a read only replica.", "EXPIRE", "deadline", "1")
	time.Sleep(80 * time.Millisecond)
	replica.expect("nil", "GET", "temporary")

	stopReplica()
	replicaConfig.MasterAddress = ""
	address, _ := startServer(t, replicaConfig)
	restarted := dial(t, address)
	restarted.run(verify)
	restarted.expectTTL("z", 1000)
	restarted.expectTTL("deadline", 1000)
	restarted.expect("2", "GET", "after")
}

func TestReplicaReconnects(t *testing.T) {
	cfg := defaultConfig(t)
	cfg.Password = "secret"
	masterAddress, stopMaster := startServer(t, cfg)
	replicaConfig := replicaOf(t, masterAddress)
	replicaConfig.MasterPassword = "secret"
	replicaAddress, _ := startServer(t, replicaConfig)

	master := dial(t, masterAddress)
	master.expect("+OK", "AUTH", "secret")
	waitForReplicas(t, master, 1)
	master.expect("+OK", "SET", "old", "1")
	master.expect(":1", "WAIT", "1", "5000")
	stopMaster()

	listener, err := net.Listen("tcp", masterAddress)
	if err != nil {
		t.Fatal(err)
	}
	serve(t, cfg, listener)
	master = dial(t, masterAddress)
	master.expect("+OK", "AUTH", "secret")
	master.expect("+OK", "SET", "new", "1")
	waitForReplicas(t, master, 1)
	replica := dial(t, replicaAddress)
	eventually(t, "the replica copies the new dataset", func() bool {
		return replica.do("KEYS", "*") == "[new]"
	})
}
