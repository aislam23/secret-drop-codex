package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const sample = "демо test #123$abc"

func local(t *testing.T) request {
	t.Helper()
	d := filepath.Join(t.TempDir(), "Папка test")
	if err := os.Mkdir(d, 0700); err != nil {
		t.Fatal(err)
	}
	r := request{Name: "MY_LOGIN", Directory: d}
	if !r.validate() {
		t.Fatal("bad fixture")
	}
	return r
}
func runGit(t *testing.T, r request, args ...string) {
	t.Helper()
	if err := exec.Command("git", append([]string{"-C", r.Directory}, args...)...).Run(); err != nil {
		t.Fatalf("git %s: %v", args[0], err)
	}
}
func put(t *testing.T, r request, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.Directory, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}
func check(t *testing.T, r request, name, data string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.Directory, name))
	if err != nil || string(b) != data {
		t.Fatalf("unexpected %s contents or missing file", name)
	}
}
func TestLocal(t *testing.T) {
	r := local(t)
	runGit(t, r, "init", "-q")
	put(t, r, ".gitignore", "/other\r\n# keep")
	put(t, r, r.File, "# keep\r\nexport MY_LOGIN=old\r\nOTHER=1\r\n")
	for range 2 {
		if !save(r, sample) {
			t.Fatal("save")
		}
		check(t, r, r.File, "# keep\r\nexport MY_LOGIN='"+sample+"'\r\nOTHER=1\r\n")
		check(t, r, ".gitignore", "/other\r\n# keep\r\n/.env\r\n/.env.secret-drop-*\r\n")
	}
	runGit(t, r, "check-ignore", "-q", r.File)
	if runtime.GOOS != "windows" {
		f, _ := os.Stat(filepath.Join(r.Directory, r.File))
		if f.Mode().Perm() != 0600 {
			t.Error("permissions")
		}
	}
	runGit(t, r, "add", "-f", r.File)
	if save(r, "change") {
		t.Fatal("tracked")
	}
}
func TestFiles(t *testing.T) {
	r := local(t)
	r.File = ".env.local"
	if !save(r, "test") {
		t.Fatal("create")
	}
	put(t, r, ".secret-drop.lock", "busy")
	if save(r, "new") {
		t.Error("lock ignored")
	}
	check(t, r, r.File, "MY_LOGIN=test\n")
}
func TestRefuseSymlinks(t *testing.T) {
	for _, name := range []string{".env", ".gitignore"} {
		r := local(t)
		put(t, r, "other", "unchanged")
		if err := os.Symlink(filepath.Join(r.Directory, "other"), filepath.Join(r.Directory, name)); err != nil {
			t.Skip("symlink privilege unavailable")
		}
		if save(r, sample) {
			t.Fatal("link")
		}
		check(t, r, "other", "unchanged")
	}
}
func TestAmbiguous(t *testing.T) {
	for _, s := range []string{"X=1\nX=2", "Y='line\nX=value\n'", "bad file", "Y=\"broken", "Y=`start\nX=still quoted\n`"} {
		if _, ok := upsertAll([]byte(s), []string{"X"}, []string{sample}); ok {
			t.Fatal("ambiguous")
		}
	}
	for _, v := range []string{"x'$(demo)", "x'\"", "x\\"} {
		if _, ok := quote(v); ok {
			t.Error("unsafe quote")
		}
	}
}
func TestValidation(t *testing.T) {
	r := local(t)
	for _, s := range []string{"../.env", ".ENV", "foo", ".env/abc", ".env..local", ".env.git/other", ".env:stream", ".env.", "/tmp/.env"} {
		bad := r
		bad.File = s
		if bad.validate() {
			t.Fatal("accepted filename")
		}
	}
	for _, s := range []string{"X=value", "2test", "x\nY", "hello world", "--env"} {
		bad := r
		bad.Name = s
		if bad.validate() {
			t.Fatal("accepted name")
		}
	}
	r.Target = "both"
	for _, s := range []string{"", "a/b/c", "evil.tld/user/repo", "-o/x", "a/..", "a/ab\n", "a/--test"} {
		bad := r
		bad.Repo = s
		if bad.validate() {
			t.Fatal("accepted repo")
		}
	}
	r.Repo = "owner/repo"
	r.Name = "github_secret"
	if r.validate() {
		t.Fatal("reserved")
	}
}
func TestGuard(t *testing.T) {
	for _, s := range []string{"sk-proj-" + strings.Repeat("a", 35), "ghp_" + strings.Repeat("1", 36), "-----BEGIN RSA PRIVATE KEY-----", "пароль: мойпароль!", "123456789:AA" + strings.Repeat("b", 33), "password=F3Ke-Password", "https://demo:demo@example.test"} {
		data, _ := json.Marshal(obj{"prompt": s})
		var out bytes.Buffer
		guard(bytes.NewReader(data), &out)
		if !strings.Contains(out.String(), `"decision":"block"`) || strings.Contains(out.String(), s) {
			t.Error("guard")
		}
	}
	for _, s := range []string{"Сохрани ключ OPENAI_API_KEY", "token: MY_API_TOKEN", "key = ${MY_KEY}", "use secret drop for DB_PASSWORD"} {
		if suspicious(s) {
			t.Error("false positive")
		}
	}
}
func TestAbort(t *testing.T) {
	r := local(t)
	r.Target = "both"
	r.Repo = "owner/example"
	for _, result := range []string{"cancel", "skip", "error", "save"} {
		handle(r, func(request) ([]string, string) { return []string{""}, result }, func(context.Context, request, string) bool { t.Fatal("sent"); return true })
		entries, _ := os.ReadDir(r.Directory)
		if len(entries) > 0 {
			t.Fatal("unexpected changes")
		}
	}
}
func TestMCP(t *testing.T) {
	for _, target := range []string{"env", "both", "github"} {
		r := local(t)
		args := obj{"name": r.Name, "target": target, "directory": r.Directory}
		if target != "env" {
			args["repo"] = "owner/repo"
		}
		var in, out bytes.Buffer
		enc := json.NewEncoder(&in)
		for _, method := range []string{"initialize", "notifications/initialized", "tools/list", "tools/call", "tools/call"} {
			req := obj{"method": method, "jsonrpc": "2.0", "params": obj{"name": "request_secret", "arguments": args}}
			if !strings.HasPrefix(method, "notifications") {
				req["id"] = 2
			}
			enc.Encode(req)
			if method == "tools/call" {
				args["value"] = "forbidden"
			}
		}
		asked, sent := 0, 0
		serve(&in, &out, func(request) ([]string, string) { asked++; return []string{sample}, "save" }, func(_ context.Context, q request, v string) bool {
			sent++
			return v == sample && q.Repo == "owner/repo"
		})
		s := out.String()
		if strings.Contains(s, sample) || strings.Contains(s, "forbidden") || asked != 1 || strings.Count(s, "\n") != 4 || !strings.Contains(s, "saved") || !strings.Contains(s, "Invalid parameters") {
			t.Error("unsafe RPC response")
		}
		if target == "env" && sent != 0 || target != "env" && sent != 1 {
			t.Error("upload count")
		}
		if target != "github" {
			check(t, r, r.File, "MY_LOGIN='"+sample+"'\n")
		} else if _, err := os.Stat(filepath.Join(r.Directory, r.File)); !os.IsNotExist(err) {
			t.Fatal("wrote local")
		}
	}
}
func TestUploadFailure(t *testing.T) {
	r := local(t)
	r.Target = "both"
	r.Repo = "owner/repo"
	msg, failed := handle(r, func(request) ([]string, string) { return []string{sample}, "save" }, func(context.Context, request, string) bool { return false })
	if !failed || !strings.Contains(msg, "saved to .env") || strings.Contains(msg, sample) {
		t.Fatal("partial result")
	}
}
func BenchmarkScan(b *testing.B) {
	s := strings.Repeat("Setup the GitHub Actions workflow. ", 20)
	for b.Loop() {
		suspicious(s)
	}
}
