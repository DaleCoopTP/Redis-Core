package aof

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type Log struct {
	directory     string
	baseName      string
	syncEachWrite bool

	mu       sync.Mutex
	entries  manifest
	file     *os.File
	unsynced bool
}

func Open(directory, baseName string, syncEachWrite bool) (*Log, error) {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return nil, fmt.Errorf("create AOF directory: %w", err)
	}
	log := &Log{directory: directory, baseName: baseName, syncEachWrite: syncEachWrite}
	entries, err := readManifest(log.manifestPath())
	if err != nil {
		return nil, fmt.Errorf("read AOF manifest: %w", err)
	}
	if len(entries) == 0 || entries[len(entries)-1].kind != kindIncremental {
		entries = append(entries, log.incrementalEntry(entries.lastSequence()+1))
		if err := entries.write(log.manifestPath()); err != nil {
			return nil, fmt.Errorf("write AOF manifest: %w", err)
		}
	}
	log.entries = entries
	if log.file, err = log.openForAppend(entries[len(entries)-1]); err != nil {
		return nil, err
	}
	return log, nil
}

func (l *Log) Append(data []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, err := l.file.Write(data); err != nil {
		return fmt.Errorf("write AOF file: %w", err)
	}
	if !l.syncEachWrite {
		l.unsynced = true
		return nil
	}
	if err := l.file.Sync(); err != nil {
		return fmt.Errorf("sync AOF file: %w", err)
	}
	return nil
}

func (l *Log) Sync() error {
	l.mu.Lock()
	file, unsynced := l.file, l.unsynced
	l.unsynced = false
	l.mu.Unlock()
	if !unsynced {
		return nil
	}
	if err := file.Sync(); err != nil && !errors.Is(err, os.ErrClosed) {
		return fmt.Errorf("sync AOF file: %w", err)
	}
	return nil
}

func (l *Log) Close() error {
	return errors.Join(l.Sync(), l.file.Close())
}

func (l *Log) Rewrite(snapshot []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	sequence := l.entries.lastSequence() + 1
	base := manifestEntry{
		filename: fmt.Sprintf("%s.%d.base.rdb", l.baseName, sequence),
		sequence: sequence,
		kind:     kindBase,
	}
	if err := writeFileSync(l.path(base), snapshot); err != nil {
		return fmt.Errorf("write AOF base file: %w", err)
	}
	incremental := l.incrementalEntry(sequence)
	file, err := l.openForAppend(incremental)
	if err != nil {
		return err
	}
	entries := manifest{base, incremental}
	if err := entries.write(l.manifestPath()); err != nil {
		return errors.Join(fmt.Errorf("write AOF manifest: %w", err), file.Close())
	}
	obsolete := l.entries
	previous := l.file
	l.entries, l.file, l.unsynced = entries, file, false
	err = previous.Close()
	for _, entry := range obsolete {
		err = errors.Join(err, os.Remove(l.path(entry)))
	}
	return err
}

func (l *Log) manifestPath() string {
	return filepath.Join(l.directory, l.baseName+".manifest")
}

func (l *Log) path(entry manifestEntry) string {
	return filepath.Join(l.directory, entry.filename)
}

func (l *Log) incrementalEntry(sequence int) manifestEntry {
	return manifestEntry{
		filename: fmt.Sprintf("%s.%d.incr.aof", l.baseName, sequence),
		sequence: sequence,
		kind:     kindIncremental,
	}
}

func (l *Log) openForAppend(entry manifestEntry) (*os.File, error) {
	file, err := os.OpenFile(l.path(entry), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open AOF file: %w", err)
	}
	return file, nil
}
