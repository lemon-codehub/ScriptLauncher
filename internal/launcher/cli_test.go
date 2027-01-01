package launcher

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/google/shlex"
)

func TestCLIAddIsLocalAndSafeToRetry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "script with spaces.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	open := func() (*LauncherService, error) { return NewLauncherServiceAt(filepath.Join(dir, "cli.db")) }
	params := []string{"--format", "a b", "one'two", "", `C:\Users\example`, "$HOME; echo literal"}
	args := append([]string{"add", "--name", "AI 脚本", "--cwd", dir, "--", path}, params...)
	var id int64
	for _, wantCreated := range []bool{true, false} {
		var stdout, stderr bytes.Buffer
		if code := RunCLI(args, &stdout, &stderr, open); code != 0 {
			t.Fatalf("add failed: %d: %s", code, &stderr)
		}
		var result struct {
			Created bool
			Entry   Entry
		}
		if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.Created != wantCreated || result.Entry.ID <= 0 || result.Entry.AllowRemote || result.Entry.ClickCount != 0 {
			t.Fatalf("unexpected add result: %+v", result)
		}
		if !wantCreated && id != result.Entry.ID {
			t.Fatal("retry must return the original entry")
		}
		id = result.Entry.ID
		got, err := shlex.Split(result.Entry.Arguments)
		if err != nil || !reflect.DeepEqual(got, params) {
			t.Fatalf("stored arguments = %#v, %v; want %#v", got, err, params)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := RunCLI([]string{"groups"}, &stdout, &stderr, open); code != 0 {
		t.Fatalf("groups failed: %s", &stderr)
	}
	var groups []cliGroup
	if err := json.Unmarshal(stdout.Bytes(), &groups); err != nil || len(groups) != 4 || groups[3].Name != "AI 添加" {
		t.Fatalf("unexpected groups: %s, %v", &stdout, err)
	}
}
