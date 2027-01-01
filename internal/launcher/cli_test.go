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

func TestCLIFullLifecycleListUpdateRunDuplicateDelete(t *testing.T) {
	dir := t.TempDir()
	open := func() (*LauncherService, error) { return NewLauncherServiceAt(filepath.Join(dir, "cli-full.db")) }
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := RunCLI(args, &stdout, &stderr, open)
		return code, stdout.String(), stderr.String()
	}

	// Add inline command with env vars and color
	code, out, errOut := run(
		"add", "--name", "问候脚本", "--group", "开发", "--inline",
		"--color", "绿色", "--env", "WHO=ScriptLauncher", "--env", "MODE=cli",
		"--", `printf '%s:%s:%s' "$WHO" "$MODE" "$1"`, "ok",
	)
	if code != 0 {
		t.Fatalf("add inline failed (%d): %s", code, errOut)
	}
	var addRes struct {
		Created bool  `json:"created"`
		Entry   Entry `json:"entry"`
	}
	if err := json.Unmarshal([]byte(out), &addRes); err != nil || !addRes.Created || !addRes.Entry.InlineScript || addRes.Entry.Color != "绿色" {
		t.Fatalf("unexpected add output: %s (%v)", out, err)
	}

	// List with group and query filter
	code, out, errOut = run("list", "--group", "开发", "--query", "问候")
	if code != 0 {
		t.Fatalf("list failed (%d): %s", code, errOut)
	}
	var listed []cliEntry
	if err := json.Unmarshal([]byte(out), &listed); err != nil || len(listed) != 1 || listed[0].GroupName != "开发" {
		t.Fatalf("unexpected list output: %s (%v)", out, err)
	}

	// Run as JSON
	code, out, errOut = run("run", "--name", "问候脚本", "--group", "开发")
	if code != 0 {
		t.Fatalf("run failed (%d): %s", code, errOut)
	}
	var execRes ExecutionResult
	if err := json.Unmarshal([]byte(out), &execRes); err != nil || execRes.Status != "success" || execRes.Output != "ScriptLauncher:cli:ok" {
		t.Fatalf("unexpected run output: %s (%v)", out, err)
	}

	// Update env vars and run in --stream mode
	code, out, errOut = run("update", "--id", "1", "--env", "WHO=Updated", "--env", "MODE=stream")
	if code != 0 {
		t.Fatalf("update failed (%d): %s", code, errOut)
	}
	code, out, errOut = run("run", "--id", "1", "--stream")
	if code != 0 || out != "Updated:stream:ok" {
		t.Fatalf("stream run = (%d, %q, %q)", code, out, errOut)
	}

	// Duplicate
	code, out, errOut = run("duplicate", "--id", "1")
	if code != 0 {
		t.Fatalf("duplicate failed (%d): %s", code, errOut)
	}
	var dup Entry
	if err := json.Unmarshal([]byte(out), &dup); err != nil || dup.Name != "问候脚本 副本" {
		t.Fatalf("unexpected duplicate output: %s (%v)", out, err)
	}

	// Delete duplicate by name
	code, out, errOut = run("delete", "--name", "问候脚本 副本")
	if code != 0 {
		t.Fatalf("delete failed (%d): %s", code, errOut)
	}
	var delRes struct {
		Deleted bool  `json:"deleted"`
		ID      int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &delRes); err != nil || !delRes.Deleted || delRes.ID != dup.ID {
		t.Fatalf("unexpected delete output: %s (%v)", out, err)
	}
}
