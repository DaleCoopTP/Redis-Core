package aof

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

const baseName = "appendonly.aof"

type recorder struct {
	snapshot string
	commands [][]string
}

func (r *recorder) LoadSnapshot(snapshot []byte) error {
	r.snapshot = string(snapshot)
	return nil
}

func (r *recorder) Apply(command []string) {
	r.commands = append(r.commands, command)
}

func openLog(t *testing.T, directory string) *Log {
	t.Helper()
	log, err := Open(directory, baseName, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.file.Close() })
	return log
}

func appendCommand(t *testing.T, log *Log, command ...string) {
	t.Helper()
	if err := log.Append(resp.AppendCommand(nil, command...)); err != nil {
		t.Fatal(err)
	}
}

func replay(t *testing.T, directory string) *recorder {
	t.Helper()
	target := &recorder{}
	if err := openLog(t, directory).Replay(target); err != nil {
		t.Fatal(err)
	}
	return target
}

func TestAppendAndReplay(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "nested")
	log := openLog(t, directory)
	appendCommand(t, log, "SET", "a", "1")
	appendCommand(t, log, "INCR", "a")

	want := [][]string{{"SET", "a", "1"}, {"INCR", "a"}}
	if got := replay(t, directory).commands; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestReplayTruncatesIncompleteTail(t *testing.T) {
	transaction := resp.AppendCommand(resp.AppendCommand(nil, "MULTI"), "SET", "b", "1")
	tails := map[string]string{
		"partial command":        "*2\r\n$3\r\nGE",
		"unfinished transaction": string(transaction),
	}
	for name, tail := range tails {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			log := openLog(t, directory)
			appendCommand(t, log, "SET", "a", "1")
			if err := log.Append([]byte(tail)); err != nil {
				t.Fatal(err)
			}
			want := [][]string{{"SET", "a", "1"}}
			if got := replay(t, directory).commands; !reflect.DeepEqual(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
			contents, err := os.ReadFile(filepath.Join(directory, baseName+".1.incr.aof"))
			if err != nil || string(contents) != string(resp.AppendCommand(nil, want[0]...)) {
				t.Errorf("file was not truncated: %q, %v", contents, err)
			}
		})
	}
}

func TestReplayRejectsCorruption(t *testing.T) {
	directory := t.TempDir()
	log := openLog(t, directory)
	if err := log.Append([]byte("garbage\r\n")); err != nil {
		t.Fatal(err)
	}
	if err := openLog(t, directory).Replay(&recorder{}); err == nil {
		t.Error("corrupted file was accepted")
	}
}

func TestRewrite(t *testing.T) {
	directory := t.TempDir()
	log := openLog(t, directory)
	appendCommand(t, log, "SET", "old", "1")
	if err := log.Rewrite([]byte("REDIS snapshot")); err != nil {
		t.Fatal(err)
	}
	appendCommand(t, log, "SET", "new", "1")

	got := replay(t, directory)
	if got.snapshot != "REDIS snapshot" || !reflect.DeepEqual(got.commands, [][]string{{"SET", "new", "1"}}) {
		t.Errorf("got %+v", got)
	}
	files, err := os.ReadDir(directory)
	if err != nil || len(files) != 3 {
		t.Errorf("obsolete files were kept: %v, %v", files, err)
	}
}

func TestOpenRejectsUnsafeManifest(t *testing.T) {
	directory := t.TempDir()
	manifest := []byte("file ../outside.aof seq 1 type i\n")
	if err := os.WriteFile(filepath.Join(directory, baseName+".manifest"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(directory, baseName, true); err == nil {
		t.Error("a path outside the directory was accepted")
	}
}
