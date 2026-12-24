package aof

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	kindBase        = "b"
	kindIncremental = "i"
	kindHistory     = "h"
)

type manifestEntry struct {
	filename string
	sequence int
	kind     string
}

type manifest []manifestEntry

func readManifest(path string) (manifest, error) {
	contents, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries manifest
	for line := range strings.Lines(string(contents)) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		entry, err := parseManifestLine(line)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		if entry.kind != kindHistory {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

func parseManifestLine(line string) (manifestEntry, error) {
	fields := strings.Fields(line)
	attributes := make(map[string]string, len(fields)/2)
	for i := 0; i+1 < len(fields); i += 2 {
		attributes[fields[i]] = fields[i+1]
	}
	entry := manifestEntry{filename: attributes["file"], kind: attributes["type"]}
	sequence, err := strconv.Atoi(attributes["seq"])
	if err != nil || entry.filename == "" || entry.filename != filepath.Base(entry.filename) {
		return manifestEntry{}, fmt.Errorf("invalid line %q", line)
	}
	entry.sequence = sequence
	switch entry.kind {
	case kindBase, kindIncremental, kindHistory:
		return entry, nil
	default:
		return manifestEntry{}, fmt.Errorf("unknown file type %q", entry.kind)
	}
}

func (m manifest) write(path string) error {
	var contents strings.Builder
	for _, entry := range m {
		fmt.Fprintf(&contents, "file %s seq %d type %s\n", entry.filename, entry.sequence, entry.kind)
	}
	temporary := path + ".tmp"
	if err := writeFileSync(temporary, []byte(contents.String())); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func (m manifest) lastSequence() int {
	last := 0
	for _, entry := range m {
		last = max(last, entry.sequence)
	}
	return last
}

func writeFileSync(path string, contents []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = file.Write(contents)
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}
