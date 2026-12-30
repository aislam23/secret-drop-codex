package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var namePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
var filePattern = regexp.MustCompile(`^\.env(?:\.[A-Za-z0-9_-]+)*$`)
var repoPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_][A-Za-z0-9._-]{0,99}$`)
var unsafeFile = errors.New("unsafe file")

func (r *request) validate() bool {
	if r.Target == "" {
		r.Target = "env"
	}
	if r.Language == "" {
		r.Language = "ru"
	}
	if (r.Language != "ru" && r.Language != "en") || (r.Name != "" && r.Names != nil) {
		return false
	}
	fields := r.fields()
	if len(fields) < 1 || len(fields) > maxFields {
		return false
	}
	seen := make(map[string]bool, len(fields))
	for _, key := range fields {
		normalized := strings.ToUpper(key)
		if !namePattern.MatchString(key) || suspicious(key) || seen[normalized] || (r.Target != "env" && strings.HasPrefix(normalized, "GITHUB_")) {
			return false
		}
		seen[normalized] = true
	}
	if r.Names != nil && len(fields) == 1 {
		r.Name = fields[0]
		r.Names = nil
	}
	switch r.Target {
	case "env":
		if r.Repo != "" {
			return false
		}
	case "github", "both":
		if !repoPattern.MatchString(r.Repo) || strings.HasSuffix(r.Repo, ".") {
			return false
		}
		if r.Target == "github" && r.File != "" {
			return false
		}
	default:
		return false
	}
	if r.File == "" {
		r.File = ".env"
	}
	if !filePattern.MatchString(r.File) || len(r.File) > 64 {
		return false
	}
	if !filepath.IsAbs(r.Directory) || strings.HasPrefix(r.Directory, `\\`) || strings.HasPrefix(r.Directory, "//") {
		return false
	}
	if runtime.GOOS == "windows" && (len(filepath.VolumeName(r.Directory)) != 2 || strings.Contains(r.Directory[2:], ":")) {
		return false
	}
	dir, e := filepath.EvalSymlinks(r.Directory)
	if e != nil || len([]rune(dir))+len(r.File) > 200 || strings.IndexFunc(dir, func(c rune) bool { return !unicode.IsPrint(c) && c != ' ' }) != -1 {
		return false
	}
	info, e := os.Stat(dir)
	if e != nil || !info.IsDir() || filepath.Base(dir) == ".git" {
		return false
	}
	r.Directory = dir
	return true
}

func handle(r request, ask promptFunc, send uploadFunc) (string, bool) {
	// Bound the whole operation, including a sequence of gh processes, within
	// the host tool timeout. Never continue uploading indefinitely after input.
	ctx, cancel := context.WithTimeout(context.Background(), 290*time.Second)
	defer cancel()
	local := r.Target != "github"
	if local && !safeDestination(r) {
		return "Cannot verify destination. Check Git, file type and tracking before retrying.", true
	}
	values, status := ask(r)
	defer clear(values)
	switch status {
	case "skip":
		return "Skipped.", false
	case "cancel":
		return "Cancelled. Nothing saved.", false
	case "save":
	default:
		return "Secure dialog unavailable. Nothing saved.", true
	}
	fields := r.fields()
	if len(values) != len(fields) {
		return "Incomplete input. Nothing saved.", true
	}
	for _, value := range values {
		if value == "" || len(value) > 16384 || strings.ContainsAny(value, "\x00\r\n") || !utf8.ValidString(value) {
			return "Each field requires one nonempty line, up to 16 KiB. Nothing saved.", true
		}
	}
	done := ""
	if local {
		if !save(r, values...) {
			return "Local save refused. Check Git, permissions, dotenv syntax and concurrent edits. GitHub unchanged.", true
		}
		done = strings.Join(fields, ", ") + " saved to " + r.File + ". "
	}
	if r.Target != "env" {
		// GitHub updates one secret at a time. Stop at the first unconfirmed upload.
		for i, key := range fields {
			one := r
			one.Name, one.Names = key, nil
			if ctx.Err() != nil || !send(ctx, one, values[i]) {
				if i > 0 {
					done += strings.Join(fields[:i], ", ") + " saved to GitHub Actions. "
				}
				done += key + ": GitHub upload not confirmed. Check gh login and repository access."
				if i+1 < len(fields) {
					done += " Not attempted: " + strings.Join(fields[i+1:], ", ") + "."
				}
				return done, true
			}
		}
		done += strings.Join(fields, ", ") + " saved to GitHub Actions."
	}
	return strings.TrimSpace(done), false
}

func upload(parent context.Context, r request, value string) bool {
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "secret", "set", r.Name, "--repo", "github.com/"+r.Repo)
	cmd.Env = append(os.Environ(), "GH_HOST=github.com", "GH_PROMPT_DISABLED=1", "GH_DEBUG=", "GH_NO_UPDATE_NOTIFIER=1")
	cmd.Stdin = strings.NewReader(value)
	// Neither channel from gh is suitable for returning to the host.
	return cmd.Run() == nil
}

func git(r request, args ...string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-C", r.Directory}, args...)...)
	for _, v := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(v), "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0")
	b, err := cmd.Output()
	return string(b), err == nil
}
func inRepo(dir string) bool {
	for {
		if _, e := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(e) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
func safeDestination(r request) bool {
	for _, name := range []string{r.File, ".gitignore"} {
		fi, err := os.Lstat(filepath.Join(r.Directory, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
			return false
		}
	}
	if !inRepo(r.Directory) {
		return true
	}
	out, ok := git(r, "ls-files", "--cached", "--", ":(icase,literal)"+r.File)
	return ok && out == ""
}

func read(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil || !fi.Mode().IsRegular() {
		return nil, unsafeFile
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !os.SameFile(fi, after) {
		return nil, unsafeFile
	}
	b, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil || len(b) > 1<<20 || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, unsafeFile
	}
	return b, nil
}

func replace(r request, path string, old, data []byte) bool {
	var nonce [16]byte
	rand.Read(nonce[:])
	tmp := filepath.Join(filepath.Dir(path), ".env.secret-drop-"+hex.EncodeToString(nonce[:]))
	// A power loss can leave the staging file behind. Verify the exact
	// staging path before writing any secret bytes to it.
	if filepath.Base(path) == r.File && inRepo(r.Directory) {
		if _, ok := git(r, "check-ignore", "-q", "--", filepath.Base(tmp)); !ok {
			return false
		}
	}
	f, err := createPrivate(tmp)
	if err != nil {
		return false
	}
	defer os.Remove(tmp)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil {
		return false
	}
	current, err := read(path)
	return err == nil && bytes.Equal(current, old) && os.Rename(tmp, path) == nil
}

func save(r request, values ...string) bool {
	if len(values) != len(r.fields()) || len(values) == 0 {
		return false
	}
	lock := filepath.Join(r.Directory, ".secret-drop.lock")
	f, err := createPrivate(lock)
	if err != nil {
		return false
	}
	defer os.Remove(lock)
	defer f.Close()
	if !safeDestination(r) {
		return false
	}
	path := filepath.Join(r.Directory, r.File)
	original, err := read(path)
	if err != nil {
		return false
	}
	updated, ok := upsertAll(original, r.fields(), values)
	if !ok {
		return false
	}
	ignore := filepath.Join(r.Directory, ".gitignore")
	b, err := read(ignore)
	if err != nil {
		return false
	}
	inGit := inRepo(r.Directory)
	additions := []string{}
	for _, entry := range []string{r.File, ".env.secret-drop-*"} {
		line := "/" + entry
		if containsLine(b, line) {
			continue
		}
		if entry == r.File && inGit {
			if _, ignored := git(r, "check-ignore", "-q", "--", r.File); ignored {
				continue
			}
		}
		additions = append(additions, line)
	}
	if len(additions) > 0 {
		nl := newline(b)
		s := string(b)
		if s != "" && !strings.HasSuffix(s, "\n") {
			s += nl
		}
		if !replace(r, ignore, b, []byte(s+strings.Join(additions, nl)+nl)) {
			return false
		}
	}
	if inGit {
		if _, ok := git(r, "check-ignore", "-q", "--", r.File); !ok {
			return false
		}
	}
	return safeDestination(r) && replace(r, path, original, updated)
}

func containsLine(b []byte, l string) bool {
	for _, s := range strings.Split(string(b), "\n") {
		if strings.TrimSuffix(s, "\r") == l {
			return true
		}
	}
	return false
}
func newline(b []byte) string {
	if bytes.Contains(b, []byte("\r\n")) {
		return "\r\n"
	}
	return "\n"
}

var assignment = regexp.MustCompile(`^([ \t]*(?:export[ \t]+)?)([A-Za-z_][A-Za-z0-9_]*)[ \t]*=[ \t]*(.*)$`)
var plain = regexp.MustCompile(`^[A-Za-z0-9_./:@%+,=~-]+$`)

func quote(s string) (string, bool) {
	if plain.MatchString(s) {
		return s, true
	}
	if strings.HasSuffix(s, `\`) {
		return "", false
	}
	if !strings.Contains(s, "'") {
		return "'" + s + "'", true
	}
	if !strings.ContainsAny(s, "\"$\x60\\") {
		return "\"" + s + "\"", true
	}
	return "", false
}

// Reject ambiguous multiline files and duplicate assignments instead of
// replacing what could be a line inside somebody else's quoted string.
func upsertAll(b []byte, fields, values []string) ([]byte, bool) {
	quoted := make(map[string]string, len(fields))
	for i, key := range fields {
		q, ok := quote(values[i])
		if !ok {
			return nil, false
		}
		quoted[key] = q
	}
	nl := newline(b)
	s := strings.TrimSuffix(string(b), nl)
	lines := []string{}
	if s != "" {
		lines = strings.Split(s, nl)
	}
	found := make(map[string]bool, len(fields))
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		m := assignment.FindStringSubmatch(line)
		if m == nil || strings.ContainsAny(line, "\r\n") {
			return nil, false
		}
		v := strings.TrimSpace(m[3])
		if len(v) > 0 && strings.ContainsRune("'\"\x60", rune(v[0])) {
			end := strings.IndexByte(v[1:], v[0]) + 1
			if end == 0 || v[end-1] == '\\' {
				return nil, false
			}
			if rest := strings.TrimSpace(v[end+1:]); rest != "" && !strings.HasPrefix(rest, "#") {
				return nil, false
			}
		}
		name := m[2]
		if q, ok := quoted[name]; ok {
			if found[name] {
				return nil, false
			}
			lines[i] = m[1] + name + "=" + q
			found[name] = true
		}
	}
	for _, name := range fields {
		if !found[name] {
			lines = append(lines, name+"="+quoted[name])
		}
	}
	result := []byte(strings.Join(lines, nl) + nl)
	return result, len(result) <= 1<<20
}
