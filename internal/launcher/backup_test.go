package launcher

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestConfigBackup(t *testing.T) {
	source := newTestService(t)
	group, err := source.CreateGroup(GroupInput{Name: "自定义", Icon: "emoji:🚀"})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := source.CreateEntry(EntryInput{GroupID: group.ID, Name: "入口", ScriptPath: "echo", WorkingDirectory: "/tmp", Arguments: "demo", Icon: "Terminal", Color: "blue", AllowRemote: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = source.db.Exec("UPDATE entries SET click_count=17"); err != nil {
		t.Fatal(err)
	}
	if err = source.SetPreference("desktop.shortcut", "Alt+K"); err != nil {
		t.Fatal(err)
	}
	if err = source.SetPreference("desktop.cardSize", "large"); err != nil {
		t.Fatal(err)
	}
	if _, err = source.db.Exec("INSERT INTO remote_access_codes VALUES('lan','test-secret')"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "test.json")
	if err = source.ExportBackup(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("test-secret")) || bytes.Contains(data, []byte("Alt+K")) {
		t.Fatal("backup leaked local settings", err)
	}
	b, err := LoadBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	if b.Entries[0].AllowRemote {
		t.Fatal("export contains remote permission")
	}
	b.Entries[0].AllowRemote = true
	target := newTestService(t)
	if _, err = target.CreateGroup(GroupInput{Name: "保留"}); err != nil {
		t.Fatal(err)
	}
	if err = target.SetPreference("desktop.resident", "true"); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []int{1, 0} {
		n, err := target.MergeBackup(b)
		if err != nil || n != expected {
			t.Fatalf("added %d: %v", n, err)
		}
	}
	state, err := target.GetState()
	if err != nil || len(state.Entries) != 1 || len(state.Groups) != 5 {
		t.Fatal(state, err)
	}
	got := state.Entries[0]
	if got.AllowRemote || got.GroupID != state.Groups[4].ID || state.Groups[4].Icon != group.Icon || got.Name != entry.Name || got.Color != entry.Color || got.ClickCount != 17 || got.Arguments != "demo" {
		t.Fatal(got)
	}
	prefs := map[string]string{}
	for _, v := range state.Settings {
		prefs[v.Key] = v.Value
	}
	if prefs["desktop.cardSize"] != "large" || prefs["desktop.resident"] != "true" {
		t.Fatal(prefs)
	}
	if n, err := source.MergeBackup(b); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	current, err := source.getEntry(entry.ID)
	if err != nil || !current.AllowRemote {
		t.Fatal("changed local permissions", err)
	}
}

func TestInvalidBackupAndRollback(t *testing.T) {
	s := newTestService(t)
	before, err := s.GetState()
	if err != nil {
		t.Fatal(err)
	}
	b := &Backup{Version: 1, AppState: AppState{Groups: []Group{{Name: "新增", ID: 20}}, Entries: []Entry{{Name: "测试", ScriptPath: "echo", ID: 11, GroupID: 19}}}}
	if _, err = s.MergeBackup(b); err == nil {
		t.Fatal("accepted dangling reference")
	}
	b.Entries[0].GroupID = 20
	b.Settings = []Setting{{Key: "desktop.resident", Value: "true"}}
	if _, err = s.MergeBackup(b); err == nil {
		t.Fatal("accepted local preference")
	}
	b.Settings = nil
	if _, err = s.db.Exec("CREATE TRIGGER abort_import BEFORE INSERT ON entries BEGIN SELECT RAISE(ABORT,'test'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.MergeBackup(b); err == nil {
		t.Fatal("expected transaction failure")
	}
	after, err := s.GetState()
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("partial import", after, err)
	}
}
