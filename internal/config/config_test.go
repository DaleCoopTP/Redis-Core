package config

import (
	"io"
	"testing"
)

func TestParse(t *testing.T) {
	config, err := Parse([]string{"--port", "7000", "--replicaof", "localhost 6379", "--appendonly", "yes"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if config.Port != 7000 || config.MasterAddress != "localhost:6379" || !config.IsReplica() || !config.AppendOnly {
		t.Errorf("got %+v", config)
	}
}

func TestParseRejectsInvalidValues(t *testing.T) {
	for _, args := range [][]string{
		{"--appendonly", "maybe"},
		{"--appendfsync", "sometimes"},
		{"--replicaof", "localhost"},
		{"--port", "http"},
		{"--unknown"},
	} {
		if _, err := Parse(args, io.Discard); err == nil {
			t.Errorf("%q was accepted", args)
		}
	}
}
