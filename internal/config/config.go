package config

import (
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
)

const (
	FsyncAlways      = "always"
	FsyncEverySecond = "everysec"
	FsyncNever       = "no"
)

type Config struct {
	Port           int
	MasterAddress  string
	MasterPassword string
	Password       string
	Dir            string
	DBFilename     string
	AppendOnly     bool
	AppendDirName  string
	AppendFilename string
	AppendFsync    string
}

type Parameter struct {
	Name  string
	Value string
}

func Parse(args []string, usage io.Writer) (Config, error) {
	workingDirectory, err := os.Getwd()
	if err != nil {
		return Config{}, err
	}
	var config Config
	var replicaOf, appendOnly string
	flags := flag.NewFlagSet("redis", flag.ContinueOnError)
	flags.SetOutput(usage)
	flags.IntVar(&config.Port, "port", 6379, "TCP port to listen on")
	flags.StringVar(&replicaOf, "replicaof", "", "master address as \"<host> <port>\"")
	flags.StringVar(&config.MasterPassword, "masterauth", "", "password used to authenticate with the master")
	flags.StringVar(&config.Password, "requirepass", "", "password that clients must send with AUTH")
	flags.StringVar(&config.Dir, "dir", workingDirectory, "directory that holds the RDB file and the AOF directory")
	flags.StringVar(&config.DBFilename, "dbfilename", "", "name of the RDB file to load at startup")
	flags.StringVar(&appendOnly, "appendonly", "no", "whether to log writes to the append-only file: yes or no")
	flags.StringVar(&config.AppendDirName, "appenddirname", "appendonlydir", "directory for append-only files, inside --dir")
	flags.StringVar(&config.AppendFilename, "appendfilename", "appendonly.aof", "base name of the append-only files")
	flags.StringVar(&config.AppendFsync, "appendfsync", FsyncEverySecond, "when to flush the append-only file: always, everysec or no")
	if err := flags.Parse(args); err != nil {
		return Config{}, err
	}

	if appendOnly != "yes" && appendOnly != "no" {
		return Config{}, fmt.Errorf("invalid --appendonly value %q, expected yes or no", appendOnly)
	}
	config.AppendOnly = appendOnly == "yes"
	if !slices.Contains([]string{FsyncAlways, FsyncEverySecond, FsyncNever}, config.AppendFsync) {
		return Config{}, fmt.Errorf("invalid --appendfsync value %q, expected always, everysec or no", config.AppendFsync)
	}
	if replicaOf != "" {
		fields := strings.Fields(replicaOf)
		if len(fields) != 2 {
			return Config{}, fmt.Errorf("invalid --replicaof value %q, expected \"<host> <port>\"", replicaOf)
		}
		config.MasterAddress = net.JoinHostPort(fields[0], fields[1])
	}
	return config, nil
}

func (c Config) IsReplica() bool {
	return c.MasterAddress != ""
}

func (c Config) Parameters() []Parameter {
	appendOnly := "no"
	if c.AppendOnly {
		appendOnly = "yes"
	}
	return []Parameter{
		{"port", strconv.Itoa(c.Port)},
		{"dir", c.Dir},
		{"dbfilename", c.DBFilename},
		{"appendonly", appendOnly},
		{"appenddirname", c.AppendDirName},
		{"appendfilename", c.AppendFilename},
		{"appendfsync", c.AppendFsync},
	}
}
