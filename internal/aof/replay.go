package aof

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

const snapshotMagic = "REDIS"

type Target interface {
	LoadSnapshot(snapshot []byte) error
	Apply(command []string)
}

func (l *Log) Replay(target Target) error {
	for i, entry := range l.entries {
		isLast := i == len(l.entries)-1
		if err := l.replayFile(entry, target, isLast); err != nil {
			return fmt.Errorf("replay AOF file %s: %w", entry.filename, err)
		}
	}
	return nil
}

func (l *Log) replayFile(entry manifestEntry, target Target, mayTruncate bool) error {
	file, err := os.Open(l.path(entry))
	if err != nil {
		return err
	}
	defer file.Close()

	if entry.kind == kindBase {
		magic := make([]byte, len(snapshotMagic))
		if _, err := io.ReadFull(file, magic); err == nil && string(magic) == snapshotMagic {
			snapshot, err := os.ReadFile(file.Name())
			if err != nil {
				return err
			}
			return target.LoadSnapshot(snapshot)
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}

	complete, err := applyCommands(file, target)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		return err
	}
	if !mayTruncate {
		return err
	}
	slog.Warn("AOF file ends with an incomplete write, truncating it", "file", entry.filename, "size", complete)
	return l.file.Truncate(complete)
}

func applyCommands(source io.Reader, target Target) (complete int64, err error) {
	reader := resp.NewReader(source)
	var transaction [][]string
	inTransaction := false
	for {
		command, err := reader.ReadCommand()
		if errors.Is(err, io.EOF) {
			if inTransaction {
				return complete, io.ErrUnexpectedEOF
			}
			return complete, nil
		}
		if err != nil {
			return complete, err
		}
		if len(command) == 0 {
			continue
		}
		switch {
		case strings.EqualFold(command[0], "MULTI"):
			inTransaction = true
		case strings.EqualFold(command[0], "EXEC"):
			for _, queued := range transaction {
				target.Apply(queued)
			}
			transaction, inTransaction = nil, false
		case inTransaction:
			transaction = append(transaction, command)
		default:
			target.Apply(command)
		}
		if !inTransaction {
			complete = reader.Consumed()
		}
	}
}
