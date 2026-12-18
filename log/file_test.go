// MFP - Miulti-Function Printers and scanners toolkit
// Logging facilities
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// File backend rotation tests

package log

import (
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// sendLogLine sends a single log line to the backend
func sendLogLine(backend Backend, line string) {
	backend.Send([]Level{LevelInfo}, [][]byte{[]byte(line)})
}

// readTextFile returns the content of the file, failing the test on error
func readTextFile(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("cannot read %s: %s", path, err)
	}

	return string(data)
}

// readGzipText returns the decompressed content of the file,
// failing the test on error
func readGzipText(t *testing.T, path string) string {
	t.Helper()

	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("cannot open %s: %s", path, err)
	}
	defer file.Close()

	reader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatalf("cannot decompress %s: %s", path, err)
	}
	defer reader.Close()

	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("cannot read %s: %s", path, err)
	}

	return string(data)
}

// backupFiles returns sorted base names of all files matching
// <path>.*.gz, including temporary "~" backups
func backupFiles(t *testing.T, path string) []string {
	t.Helper()

	files, err := filepath.Glob(path + ".*.gz")
	if err != nil {
		t.Fatalf("cannot list backups of %s: %s", path, err)
	}

	names := make([]string, len(files))
	for i, file := range files {
		names[i] = filepath.Base(file)
	}
	sort.Strings(names)

	return names
}

// assertBackups verifies the exact set of backup files and that each
// backup contains its expected text and none of the unwanted ones
func assertBackups(t *testing.T, path string, expected []string, unwanted ...string) {
	t.Helper()

	base := filepath.Base(path)
	want := make([]string, len(expected))
	for i, text := range expected {
		name := base + "." + strconv.Itoa(i) + ".gz"
		want[i] = name

		actual := readGzipText(t, path+"."+strconv.Itoa(i)+".gz")
		if !strings.Contains(actual, text) {
			t.Errorf("backup %s does not contain %q", name, text)
		}
		for _, other := range unwanted {
			if strings.Contains(actual, other) {
				t.Errorf("backup %s contains %q", name, other)
			}
		}
	}

	got := backupFiles(t, path)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("wrong backups for %s: got %v, expected %v", path, got, want)
	}
}

// assertActiveLog verifies the active log contains want and none of unwanted
func assertActiveLog(t *testing.T, path, want string, unwanted ...string) {
	t.Helper()

	actual := readTextFile(t, path)
	if !strings.Contains(actual, want) {
		t.Errorf("active log does not contain %q", want)
	}
	for _, text := range unwanted {
		if strings.Contains(actual, text) {
			t.Errorf("active log contains %q", text)
		}
	}
}

// TestFileBackendRotateSingleBackup verifies that backups == 1 keeps
// the compressed previous log as <path>.0.gz after every rotation
func TestFileBackendRotateSingleBackup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	backend := NewFileBackend(path, 10, 1)

	sendLogLine(backend, "first line")
	sendLogLine(backend, "second line")

	assertBackups(t, path, []string{"first line"}, "second line")
	assertActiveLog(t, path, "second line", "first line")

	sendLogLine(backend, "third line")

	assertBackups(t, path, []string{"second line"}, "first line", "third line")
	assertActiveLog(t, path, "third line", "first line", "second line")
}

// TestFileBackendRotateNoBackups verifies that backups == 0 creates
// no backup files and removes stale backups during rotation
func TestFileBackendRotateNoBackups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	backend := NewFileBackend(path, 10, 0)

	sendLogLine(backend, "first line")
	if err := os.WriteFile(path+".0.gz", []byte("stale"), 0644); err != nil {
		t.Fatalf("cannot create stale backup: %s", err)
	}

	sendLogLine(backend, "second line")

	assertBackups(t, path, nil)
	assertActiveLog(t, path, "second line", "first line")
}

// TestFileBackendRotateMultipleBackups verifies the circular backup
// rotation for backups > 1, including pruning of the oldest backup
func TestFileBackendRotateMultipleBackups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	backend := NewFileBackend(path, 10, 3)

	sendLogLine(backend, "first line")
	sendLogLine(backend, "second line")
	assertBackups(t, path, []string{"first line"}, "second line")

	sendLogLine(backend, "third line")
	assertBackups(t, path, []string{"second line", "first line"}, "third line")

	sendLogLine(backend, "fourth line")
	assertBackups(t, path, []string{"third line", "second line", "first line"},
		"fourth line")

	sendLogLine(backend, "fifth line")
	assertBackups(t, path, []string{"fourth line", "third line", "second line"},
		"first line", "fifth line")
	assertActiveLog(t, path, "fifth line",
		"first line", "second line", "third line", "fourth line")
}
