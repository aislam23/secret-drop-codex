package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func batch(t *testing.T) request {
	t.Helper()
	r := local(t)
	r.Name = ""
	r.Names = []string{"BOT_TOKEN", "OPENAI_API_KEY", "DB_PASSWORD"}
	if !r.validate() {
		t.Fatal("invalid batch")
	}
	return r
}

func TestBatchRPC(t *testing.T) {
	r := batch(t)
	runGit(t, r, "init", "-q")
	put(t, r, ".env", "# keep\r\nexport DB_PASSWORD=old\r\nOTHER=1\r\n")
	values := []string{"synthetic:1", "пример #2", "test$3"}
	calls := 0
	data, _ := json.Marshal(obj{"jsonrpc": "2.0", "id": 7, "method": "tools/call", "params": obj{"name": "request_secret", "arguments": obj{"names": r.Names, "directory": r.Directory}}})
	var out bytes.Buffer
	serve(bytes.NewReader(data), &out, func(q request) ([]string, string) {
		calls++
		if strings.Join(q.fields(), ",") != strings.Join(r.Names, ",") || display(q).save != "Сохранить всё" || display(q).skip != "" {
			t.Error("form metadata")
		}
		return append([]string(nil), values...), "save"
	}, nil)
	if calls != 1 || !strings.Contains(out.String(), "BOT_TOKEN, OPENAI_API_KEY, DB_PASSWORD saved to .env.") {
		t.Fatal("expected one form, three names")
	}
	for _, v := range values {
		if strings.Contains(out.String(), v) {
			t.Fatal("unexpected value in response")
		}
	}
	check(t, r, ".env", "# keep\r\nexport DB_PASSWORD='test$3'\r\nOTHER=1\r\nBOT_TOKEN=synthetic:1\r\nOPENAI_API_KEY='пример #2'\r\n")
	runGit(t, r, "check-ignore", "-q", ".env")
}

func TestBatchValidation(t *testing.T) {
	r := batch(t)
	for _, names := range [][]string{{}, {"X", "X"}, {"x", "X"}, {"A", "BAD=VALUE"}, {"A", ""}, {"GITHUB_TOKEN", "B"}, {"A", "--env"}, make([]string, maxFields+1)} {
		bad := r
		bad.Names = names
		bad.Target = "both"
		bad.Repo = "me/demo"
		if bad.validate() {
			t.Error("invalid group accepted")
		}
	}
	both := r
	both.Name = "ALSO"
	if both.validate() {
		t.Error("mixed request accepted")
	}
	single := r
	single.Names = []string{"ONE"}
	if !single.validate() || single.Name != "ONE" || display(single).skip == "" || single.inputTimeout() != 50*time.Second {
		t.Error("compact form not selected")
	}
	r.Language = "en"
	if display(r).save != "Save all" {
		t.Error("English form")
	}
	for _, bad := range []obj{{"value": "dummy"}, {"values": []string{"dummy"}}, {"names": []any{obj{"key": "A", "value": "dummy"}}}} {
		args := obj{"directory": r.Directory, "names": r.Names}
		for k, v := range bad {
			args[k] = v
		}
		in, _ := json.Marshal(obj{"id": 8, "method": "tools/call", "params": obj{"name": "request_secret", "arguments": args}})
		var out bytes.Buffer
		serve(bytes.NewReader(in), &out, func(request) ([]string, string) { t.Fatal("unexpected prompt"); return nil, "" }, nil)
		if strings.Contains(out.String(), "dummy") || !strings.Contains(out.String(), "Invalid parameters") {
			t.Fatal("leaked or accepted unexpected argument")
		}
	}
}

func TestBatchNoPartialSave(t *testing.T) {
	r := batch(t)
	r.Target = "both"
	r.Repo = "me/demo"
	const initial = "BOT_TOKEN=keep\n"
	put(t, r, ".env", initial)
	for _, tc := range []struct {
		v      []string
		action string
	}{
		{[]string{"demo-one-a7", "two", "three"}, "cancel"},
		{[]string{"demo-one-a7", "two", ""}, "save"},
		{[]string{"demo-one-a7", "two"}, "save"},
		{[]string{"demo-one-a7", "two", "x'$(unsafe)"}, "save"},
		{[]string{"demo-one-a7", "two", "bad\nline"}, "save"},
		{[]string{"demo-one-a7", "two", strings.Repeat("a", 16385)}, "save"},
	} {
		msg, failed := handle(r, func(request) ([]string, string) { return tc.v, tc.action }, func(context.Context, request, string) bool { t.Fatal("unexpected upload"); return false })
		if tc.action == "save" && !failed || strings.Contains(msg, "demo-one-a7") {
			t.Fatal("invalid result")
		}
		check(t, r, ".env", initial)
		entries, _ := os.ReadDir(r.Directory)
		if len(entries) != 1 {
			t.Error("unexpected files")
		}
	}
	put(t, r, ".env", "DB_PASSWORD=x\nDB_PASSWORD=y\n")
	if save(r, "demo-one-a7", "two", "three") {
		t.Fatal("duplicate in existing file")
	}
	check(t, r, ".env", "DB_PASSWORD=x\nDB_PASSWORD=y\n")
}

func TestBatchGitHub(t *testing.T) {
	for _, target := range []string{"github", "both"} {
		for _, failAt := range []int{1, -1} {
			r := batch(t)
			r.Target = target
			r.Repo = "owner/example"
			values := []string{"demo-A", "demo-B", "demo-C"}
			uploads := 0
			msg, err := handle(r, func(request) ([]string, string) { return append([]string(nil), values...), "save" }, func(_ context.Context, q request, v string) bool {
				i := uploads
				uploads++
				if q.Name != r.Names[i] || q.Repo != r.Repo || v != values[i] {
					t.Error("wrong upload order")
				}
				return i != failAt
			})
			if strings.Contains(msg, "demo-") {
				t.Fatal("value in status")
			}
			if failAt < 0 {
				if err || uploads != 3 {
					t.Fatal("missing uploads")
				}
			} else if !err || uploads != 2 || !strings.Contains(msg, "BOT_TOKEN saved to GitHub Actions.") || !strings.Contains(msg, "OPENAI_API_KEY: GitHub upload not confirmed") || !strings.Contains(msg, "Not attempted: DB_PASSWORD.") {
				t.Error("incorrect partial upload report")
			}
			if target == "both" {
				check(t, r, ".env", "BOT_TOKEN=demo-A\nOPENAI_API_KEY=demo-B\nDB_PASSWORD=demo-C\n")
			} else {
				files, _ := os.ReadDir(r.Directory)
				if len(files) != 0 {
					t.Error("unexpected local copy")
				}
			}
		}
	}
}
