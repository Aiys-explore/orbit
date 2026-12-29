package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orbit/internal/model"
)

func TestDeskFoundation(t *testing.T) {
	e := newTestEnv(t)
	client := func() string {
		code, b := e.do(t, "POST", "/api/projects", map[string]string{"Kind": "client", "Title": "Test"})
		var v struct{ Client string }
		if code != 200 || json.Unmarshal(b, &v) != nil {
			t.Fatal(code, string(b))
		}
		return v.Client
	}
	folder := filepath.Join(e.dir, "work")
	other := filepath.Join(e.dir, "other")
	for _, dir := range []string{other, filepath.Join(folder, ".agents", "skills", "report"), filepath.Join(folder, "输出"), filepath.Join(folder, "handoff")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"README.md", "handoff/六月.md", ".agents/skills/report/SKILL.md", "report_SOP.txt", "输出/report.xlsx", "private.env", "ignore.exe", "~$work.xlsx"} {
		if err := os.WriteFile(filepath.Join(folder, path), []byte("local"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	post := func(in deskInput, status int, out any) {
		t.Helper()
		code, b := e.do(t, "POST", "/api/workspaces", in)
		if code != status {
			t.Fatalf("%s: %d %s", in.Action, code, b)
		}
		if out != nil && json.Unmarshal(b, out) != nil {
			t.Fatal(string(b))
		}
	}
	icon := "📊"
	in := deskInput{Action: "discover", Client: client(), Name: "Test", Folders: []string{folder}, Icon: &icon}
	var scan deskDiscovery
	post(in, 200, &scan)
	if len(scan.Files) != 4 || len(scan.Outputs) != 1 || filepath.Base(scan.Outputs[0].Path) != "report.xlsx" {
		t.Fatalf("%+v", scan)
	}
	for _, f := range scan.Files {
		if f.Text != "" {
			t.Fatal("content before linking")
		}
	}
	in.Action = "save"
	var data struct {
		Project         deskProject
		ProjectSessions []model.Session
	}
	post(in, 200, &data)
	if data.Project.Icon != icon {
		t.Fatal(data.Project)
	}
	in.ID, in.Revision = data.Project.ID, data.Project.Revision
	folder = data.Project.Folders[0]
	another := client()
	post(deskInput{Client: another, Action: "discover", Folders: []string{folder}}, 400, nil)
	post(deskInput{Client: another, Action: "files", ID: in.ID}, 404, nil)
	in.Action = "files"
	post(in, 200, &scan)
	want := map[string]bool{"readme": true, "skill": true, "sop": true, "handoff": true}
	for _, f := range scan.Files {
		if !want[f.Kind] || f.Text != "local" {
			t.Fatal(f)
		}
		delete(want, f.Kind)
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
	in.Action = "createDocument"
	in.Kind, in.Filename, in.Body, in.Folder = "memory", "MEMORY.md", "核对后写入", folder
	post(in, 409, nil)
	in.Confirm = true
	for _, change := range []func(*deskInput){
		func(v *deskInput) { v.Revision = "old" },
		func(v *deskInput) { v.Folder = other },
		func(v *deskInput) { v.Filename = "../MEMORY.md" },
		func(v *deskInput) { v.Filename = "SKILL.md" },
		func(v *deskInput) { v.Filename = "MEMORY-xxx.md" },
		func(v *deskInput) { v.Body = strings.Repeat("a", 32769) },
	} {
		bad := in
		change(&bad)
		post(bad, 409, nil)
	}
	if _, err := os.Stat(filepath.Join(folder, "MEMORY.md")); !os.IsNotExist(err) {
		t.Fatal("unexpected write")
	}
	post(in, 200, nil)
	in.Body = "different"
	post(in, 409, nil)
	in.Filename = "MEMORY-001.md"
	post(in, 200, nil)
	b, err := os.ReadFile(filepath.Join(folder, "MEMORY.md"))
	if err != nil || string(b) != "核对后写入" {
		t.Fatal("overwritten")
	}
	e.srv.desks = nil
	for _, dir := range []string{folder, other} {
		e.st.ApplyHookEvent(model.HookEvent{Agent: "codex", SessionID: filepath.Base(dir), Name: "UserPromptSubmit", Prompt: "test", CWD: dir})
	}
	in.Action = "read"
	post(in, 200, &data)
	if data.Project.Icon != icon || len(data.ProjectSessions) != 1 || data.ProjectSessions[0].Key != "codex:work" || data.ProjectSessions[0].CWD != folder {
		t.Fatalf("%+v", data)
	}
}

func TestDeskFoundationLinks(t *testing.T) {
	dir, err := deskFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "MEMORY.md"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "memory")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(filepath.Join(outside, "MEMORY.md"), filepath.Join(dir, "MEMORY.md")); err != nil {
		t.Fatal(err)
	}
	if got := deskDiscover([]string{dir}, true); len(got.Files) != 0 {
		t.Fatal(got)
	}
	p := deskData{deskProject: deskProject{Folders: []string{dir}, Revision: "1"}}
	if p.createDocument(deskInput{Confirm: true, Folder: dir, Kind: "memory", Filename: "MEMORY.md", Revision: "1", Body: "new"}) == nil {
		t.Fatal("link write")
	}
}

func TestDeskFoundationPreviewLimit(t *testing.T) {
	dir, err := deskFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"MEMORY.md": strings.Repeat("记", 6000), "SOP.md": "a\x00b", "HANDOFF.md": "交接"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	scan := deskDiscover([]string{dir}, true)
	if len(scan.Warnings) == 0 || len(scan.Files) != 3 {
		t.Fatal("missing invalid text warning or document")
	}
	for _, f := range scan.Files {
		switch f.Kind {
		case "memory":
			if !f.Limited || f.Text != strings.Repeat("记", 5461) {
				t.Fatal("incorrect UTF-8 truncation")
			}
		case "sop":
			if !f.Limited || f.Text != "" {
				t.Fatal("binary preview")
			}
		case "handoff":
			if f.Limited || f.Text != "交接" {
				t.Fatal("valid preview")
			}
		default:
			t.Fatal(f.Kind)
		}
	}
}
