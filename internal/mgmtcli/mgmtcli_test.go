package mgmtcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kodbrew/openconsentry/internal/mgmtclient"
	"github.com/kodbrew/openconsentry/internal/panel"
)

// A low-entropy fake; never a real token.
const fakeToken = "oc_mgmt_xxxxxxxxxxxxxxxxxxxxxxxx"

// fakeServer answers every operation of the document with a canned body
// and records which operations were called, with their requests.
type fakeServer struct {
	*httptest.Server
	mu      sync.Mutex
	calls   []string
	reqs    []recorded
	answers map[string]string // operationId → JSON body
	status  map[string]int
}

type recorded struct {
	op, method, path, query, idem, auth string
	body                                []byte
}

func newFake(t *testing.T) *fakeServer {
	t.Helper()
	ops, err := mgmtclient.Operations()
	if err != nil {
		t.Fatal(err)
	}
	type matcher struct {
		op mgmtclient.Operation
		re *regexp.Regexp
	}
	var ms []matcher
	for _, op := range ops {
		re := regexp.MustCompile(`^` + regexp.MustCompile(`\\\{[^}]+\\\}`).ReplaceAllString(regexp.QuoteMeta(op.Path), `[^/]+`) + `$`)
		ms = append(ms, matcher{op, re})
	}
	f := &fakeServer{answers: map[string]string{}, status: map[string]int{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var hit string
		for _, m := range ms {
			// A literal segment (tokens/self) wins over a parameter ({id}).
			if m.op.Method == r.Method && m.re.MatchString(r.URL.EscapedPath()) &&
				(hit == "" || !strings.Contains(m.op.Path, "{")) {
				hit = m.op.ID
			}
		}
		f.mu.Lock()
		f.calls = append(f.calls, hit)
		f.reqs = append(f.reqs, recorded{op: hit, method: r.Method, path: r.URL.EscapedPath(), query: r.URL.RawQuery,
			idem: r.Header.Get("Idempotency-Key"), auth: r.Header.Get("Authorization"), body: body})
		ans, st := f.answers[hit], f.status[hit]
		f.mu.Unlock()
		if hit == "" {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"no such route"}}`))
			return
		}
		if ans == "" {
			ans = `{"ok":true}`
		}
		if st == 0 {
			st = 200
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(st)
		_, _ = w.Write([]byte(ans))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeServer) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.reqs = nil, nil
}

// run runs a command against the fake server and returns its output.
func (f *fakeServer) run(t *testing.T, stdin string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errb bytes.Buffer
	env := map[string]string{mgmtclient.EnvURL: f.URL, mgmtclient.EnvToken: fakeToken}
	err = Run(context.Background(), IO{Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errb,
		Getenv: func(k string) string { return env[k] }, Version: "test"}, args)
	return out.String(), errb.String(), err
}

// TestRunnerResolvesEveryTokenOperation is the CLI parity test: every
// operation a token may call, in the document and in the server's route
// table, can be sent with `openconsentry api <operationId>`, to the right
// method and path.
func TestRunnerResolvesEveryTokenOperation(t *testing.T) {
	ops, err := mgmtclient.Operations()
	if err != nil {
		t.Fatal(err)
	}
	f := newFake(t)
	sent := map[string]bool{} // "METHOD /api/v1/path-template"
	n := 0
	for _, op := range ops {
		if op.TokenCallable() != nil {
			continue
		}
		n++
		args := []string{"api", op.ID}
		want := op.Path
		for _, p := range op.PathParams {
			v := "v-" + p
			want = strings.Replace(want, "{"+p+"}", v, 1)
			switch p {
			case "ws":
				args = append(args, "--ws", v)
			case "id":
				args = append(args, "--id", v)
			default:
				args = append(args, "--param", p+"="+v)
			}
		}
		if op.HasBody {
			args = append(args, "--body", "{}")
		}
		f.reset()
		if _, _, err := f.run(t, "", args...); err != nil {
			t.Errorf("%s: %v", op.ID, err)
			continue
		}
		if len(f.reqs) != 1 {
			t.Errorf("%s: %d requests", op.ID, len(f.reqs))
			continue
		}
		r := f.reqs[0]
		if r.method != op.Method || r.path != want || r.op != op.ID {
			t.Errorf("%s: sent %s %s (%s), want %s %s", op.ID, r.method, r.path, r.op, op.Method, want)
		}
		if (r.idem != "") != op.Create {
			t.Errorf("%s: Idempotency-Key %q, create %v", op.ID, r.idem, op.Create)
		}
		sent[op.Method+" "+op.Path] = true
	}
	if n < 30 {
		t.Fatalf("only %d token operations in the document", n)
	}
	// The route table is the source of truth; the document is tested
	// against it in internal/panel. Check the runner reaches every token
	// route of the table too.
	for _, rt := range panel.ManagementRoutes() {
		if rt.CookieOnly() {
			continue
		}
		if !sent[rt.Method+" "+panel.APIPrefix+rt.Path] {
			t.Errorf("route %s is open to tokens but the runner cannot send it", rt.Pattern())
		}
	}
}

func TestRunnerRefusesCookieOnlyAndPublicOperations(t *testing.T) {
	f := newFake(t)
	ops, _ := mgmtclient.Operations()
	refused := 0
	for _, op := range ops {
		if op.TokenCallable() == nil {
			continue
		}
		refused++
		_, _, err := f.run(t, "", "api", op.ID, "--ws", "shop", "--id", "x")
		if err == nil {
			t.Errorf("%s was sent", op.ID)
			continue
		}
		if op.Scope == mgmtclient.ScopePublic {
			if !strings.Contains(err.Error(), "needs no token") {
				t.Errorf("%s: %v", op.ID, err)
			}
		} else if !strings.Contains(err.Error(), "closed to management tokens") {
			t.Errorf("%s: %v", op.ID, err)
		}
	}
	if refused == 0 || len(f.reqs) != 0 {
		t.Errorf("%d refused, %d requests sent", refused, len(f.reqs))
	}
	out, _, err := f.run(t, "", "api", "--list")
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range ops {
		listed := regexp.MustCompile(`(?m)^` + op.ID + `\s`).MatchString(out)
		if listed != (op.TokenCallable() == nil) {
			t.Errorf("--list: %s listed %v", op.ID, listed)
		}
	}
	if !strings.Contains(out, "createDocument") || !strings.Contains(out, "documents:write") {
		t.Errorf("--list:\n%s", out)
	}
}

func TestRunnerArguments(t *testing.T) {
	f := newFake(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "doc.json")
	if err := os.WriteFile(file, []byte(`{"key":"terms","name":"Terms"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args    []string
		stdin   string
		wantErr string
		check   func(r recorded) bool
	}{
		{args: []string{"api", "createDocument", "--ws", "shop", "--body", "@" + file},
			check: func(r recorded) bool { return string(r.body) == `{"key":"terms","name":"Terms"}` && r.idem != "" }},
		{args: []string{"api", "createDocument", "--ws", "shop", "--body", "-"}, stdin: `{"key":"a"}`,
			check: func(r recorded) bool { return string(r.body) == `{"key":"a"}` }},
		{args: []string{"api", "listDocuments", "--ws", "shop", "--query", "archived=1"},
			check: func(r recorded) bool { return r.query == "archived=1" && r.idem == "" }},
		{args: []string{"api", "getDocumentVersion", "--ws", "shop", "--id", "d1", "--param", "n=3"},
			check: func(r recorded) bool { return r.path == "/api/v1/workspaces/shop/documents/d1/versions/3" }},
		{args: []string{"api", "createDocument", "--ws", "shop"}, wantErr: "needs a request body"},
		{args: []string{"api", "createDocument", "--ws", "shop", "--body", "{"}, wantErr: "not valid JSON"},
		{args: []string{"api", "listDocuments", "--ws", "shop", "--body", "{}"}, wantErr: "takes no request body"},
		{args: []string{"api", "listDocuments", "--ws", "shop", "--query", "nope=1"}, wantErr: `no query parameter "nope"`},
		{args: []string{"api", "listDocuments"}, wantErr: `path parameter "ws"`},
		{args: []string{"api", "listDocuments", "--ws", "shop", "--id", "x"}, wantErr: `no path parameter "id"`},
		{args: []string{"api", "noSuchOperation"}, wantErr: "unknown operation"},
		{args: []string{"api", "--ws", "shop"}, wantErr: "operationId comes first"},
		{args: []string{"api", "listWorkspaces", "extra"}, wantErr: "unexpected argument"},
		{args: []string{"api", "listWorkspaces", "--token", fakeToken}, wantErr: "flag provided but not defined"},
	} {
		f.reset()
		_, _, err := f.run(t, tc.stdin, tc.args...)
		name := strings.Join(tc.args, " ")
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s: err %v, want %q", name, err, tc.wantErr)
			}
			if len(f.reqs) != 0 {
				t.Errorf("%s: sent a request", name)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(f.reqs) != 1 || !tc.check(f.reqs[0]) {
			t.Errorf("%s: requests %+v", name, f.reqs)
		}
	}
}

// TestShortCommandsMatchSpec: every short command's operations exist in the
// document, are open to tokens and need the scope the command says.
func TestShortCommandsMatchSpec(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Commands {
		if seen[c.Name] {
			t.Errorf("command %q twice", c.Name)
		}
		seen[c.Name] = true
		if len(c.Calls) == 0 {
			t.Errorf("%s: no operation", c.Name)
		}
		if !strings.HasPrefix(c.Usage, c.Name) {
			t.Errorf("%s: usage %q", c.Name, c.Usage)
		}
		for _, k := range c.Calls {
			op, err := mgmtclient.Lookup(k.Op)
			if err != nil {
				t.Errorf("%s: %v", c.Name, err)
				continue
			}
			if err := op.TokenCallable(); err != nil {
				t.Errorf("%s: %v", c.Name, err)
			}
			if op.Scope != k.Scope {
				t.Errorf("%s: %s needs scope %q in the document, the command says %q", c.Name, k.Op, op.Scope, k.Scope)
			}
		}
	}
	// The server's own commands keep their names.
	for _, name := range []string{"serve", "migrate", "user", "verify", "token", "tombstone-key", "healthcheck", "version", "help"} {
		if Is(name) {
			t.Errorf("%q is taken by a management API command", name)
		}
	}
}

// TestShortCommands runs every short command against the fake server and
// checks the operations it sends.
func TestShortCommands(t *testing.T) {
	f := newFake(t)
	dir := t.TempDir()
	html := filepath.Join(dir, "terms.html")
	gate := filepath.Join(dir, "gate.json")
	_ = os.WriteFile(html, []byte("<p>Yeni metin</p>"), 0o600)
	_ = os.WriteFile(gate, []byte(`{"key":"signup","name":"Sign-up","documents":[{"document_id":"d1","required":true}]}`), 0o600)

	f.answers["startDraft"] = `{"number":3,"status":"draft","revision":7,"change_summary":"old summary"}`
	f.answers["getDocumentVersion"] = `{"version":{"number":3},"contents":[{"language":"en","title":"Terms","body_html":"<p>en</p>"},{"language":"tr","title":"Koşullar","body_html":"<p>eski</p>"}]}`
	f.answers["getDocument"] = `{"versions":[{"number":2,"status":"published","revision":1},{"number":3,"status":"draft","revision":8}]}`
	f.answers["listGates"] = `{"gates":[{"id":"g1","key":"other"}]}`

	cases := []struct {
		args  []string
		calls []string
		check func(t *testing.T, reqs []recorded)
	}{
		{[]string{"whoami"}, []string{"getTokenSelf"}, nil},
		{[]string{"ws", "create", "--slug", "shop", "--name", "Shop", "--languages", "en, tr"}, []string{"createWorkspace"},
			func(t *testing.T, r []recorded) {
				wantJSON(t, r[0].body, `{"languages":["en","tr"],"name":"Shop","slug":"shop"}`)
			}},
		{[]string{"ws", "list"}, []string{"listWorkspaces"}, nil},
		{[]string{"ws", "archive", "--ws", "shop"}, []string{"archiveWorkspace"},
			func(t *testing.T, r []recorded) { wantJSON(t, r[0].body, `{"archived":true}`) }},
		{[]string{"ws", "archive", "--ws", "shop", "--restore"}, []string{"archiveWorkspace"},
			func(t *testing.T, r []recorded) { wantJSON(t, r[0].body, `{"archived":false}`) }},
		{[]string{"doc", "create", "--ws", "shop", "--key", "terms", "--name", "Terms", "--category", "contract"},
			[]string{"createDocument"},
			func(t *testing.T, r []recorded) {
				wantJSON(t, r[0].body, `{"category":"contract","key":"terms","name":"Terms"}`)
			}},
		{[]string{"doc", "list", "--ws", "shop", "--archived"}, []string{"listDocuments"},
			func(t *testing.T, r []recorded) {
				if r[0].query != "archived=1" {
					t.Errorf("query %q", r[0].query)
				}
			}},
		{[]string{"draft", "save", "--ws", "shop", "--doc", "d1", "--lang", "tr", "--html-file", html},
			[]string{"startDraft", "getDocumentVersion", "saveDraft"},
			func(t *testing.T, r []recorded) {
				if r[1].path != "/api/v1/workspaces/shop/documents/d1/versions/3" {
					t.Errorf("version path %s", r[1].path)
				}
				wantJSON(t, r[2].body, `{"change_summary":"old summary","revision":7,"contents":[
					{"language":"en","title":"Terms","body_html":"<p>en</p>"},
					{"language":"tr","title":"Koşullar","body_html":"<p>Yeni metin</p>"}]}`)
			}},
		{[]string{"draft", "save", "--ws", "shop", "--doc", "d1", "--lang", "de", "--html-file", html, "--title", "AGB",
			"--summary", "German"},
			[]string{"startDraft", "getDocumentVersion", "saveDraft"},
			func(t *testing.T, r []recorded) {
				wantJSON(t, r[2].body, `{"change_summary":"German","revision":7,"contents":[
					{"language":"en","title":"Terms","body_html":"<p>en</p>"},
					{"language":"tr","title":"Koşullar","body_html":"<p>eski</p>"},
					{"language":"de","title":"AGB","body_html":"<p>Yeni metin</p>"}]}`)
			}},
		{[]string{"draft", "publish", "--ws", "shop", "--doc", "d1", "--effective-at", "2027-01-01T03:00:00+03:00"},
			[]string{"getDocument", "publishDraft"},
			func(t *testing.T, r []recorded) {
				wantJSON(t, r[1].body, `{"revision":8,"effective_at":"2027-01-01T00:00:00Z"}`)
			}},
		{[]string{"gate", "apply", "--ws", "shop", "--file", gate}, []string{"listGates", "createGate"},
			func(t *testing.T, r []recorded) {
				if r[1].idem == "" {
					t.Error("createGate without Idempotency-Key")
				}
			}},
		{[]string{"key", "create", "--ws", "shop", "--mode", "live", "--name", "backend"}, []string{"createKey"},
			func(t *testing.T, r []recorded) { wantJSON(t, r[0].body, `{"mode":"live","name":"backend"}`) }},
		{[]string{"key", "create", "--ws", "shop", "--mode", "live", "--name", "pay", "--scopes", "documents:list, consents:write"}, []string{"createKey"},
			func(t *testing.T, r []recorded) {
				wantJSON(t, r[0].body, `{"mode":"live","name":"pay","purpose":"scoped","scopes":["documents:list","consents:write"]}`)
			}},
		{[]string{"key", "revoke", "--ws", "shop", "--id", "k1"}, []string{"revokeKey"}, nil},
		{[]string{"audit", "list", "--ws", "shop", "--before", "42"}, []string{"listAudit"},
			func(t *testing.T, r []recorded) {
				if r[0].query != "before=42" {
					t.Errorf("query %q", r[0].query)
				}
			}},
	}
	covered := map[string]bool{}
	for _, tc := range cases {
		f.reset()
		name := strings.Join(tc.args, " ")
		if _, _, err := f.run(t, "", tc.args...); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !slices.Equal(f.calls, tc.calls) {
			t.Errorf("%s: sent %v, want %v", name, f.calls, tc.calls)
			continue
		}
		for _, r := range f.reqs {
			if r.auth != "Bearer "+fakeToken {
				t.Errorf("%s: Authorization %q", name, r.auth)
			}
			op, _ := mgmtclient.Lookup(r.op)
			if (r.idem != "") != op.Create {
				t.Errorf("%s: %s with Idempotency-Key %q", name, r.op, r.idem)
			}
		}
		if tc.check != nil {
			tc.check(t, f.reqs)
		}
		if len(tc.args) == 1 {
			covered[tc.args[0]] = true
		} else {
			covered[tc.args[0]+" "+tc.args[1]] = true
		}
	}
	for _, c := range Commands {
		if !covered[c.Name] {
			t.Errorf("command %q is not tested", c.Name)
		}
	}

	// gate apply replaces a gate that exists.
	f.answers["listGates"] = `{"gates":[{"id":"g9","key":"signup"}]}`
	f.reset()
	if _, stderr, err := f.run(t, "", "gate", "apply", "--ws", "shop", "--file", gate); err != nil ||
		!slices.Equal(f.calls, []string{"listGates", "updateGate"}) || f.reqs[1].path != "/api/v1/workspaces/shop/gates/g9" ||
		!strings.Contains(stderr, "Updated") {
		t.Errorf("gate apply on an existing gate: %v %v", err, f.calls)
	}

	// draft publish without a draft sends nothing more.
	f.answers["getDocument"] = `{"versions":[{"number":2,"status":"published","revision":1}]}`
	f.reset()
	if _, _, err := f.run(t, "", "draft", "publish", "--ws", "shop", "--doc", "d1"); err == nil ||
		!strings.Contains(err.Error(), "no draft") || len(f.calls) != 1 {
		t.Errorf("draft publish without a draft: %v %v", err, f.calls)
	}

	// A new language needs a title.
	f.reset()
	if _, _, err := f.run(t, "", "draft", "save", "--ws", "shop", "--doc", "d1", "--lang", "fr", "--html-file", html); err == nil ||
		!strings.Contains(err.Error(), "--title") || slices.Contains(f.calls, "saveDraft") {
		t.Errorf("draft save of a new language without a title: %v %v", err, f.calls)
	}

	// Required flags.
	for _, args := range [][]string{{"doc", "create", "--ws", "shop", "--name", "x"}, {"key", "create", "--ws", "shop"},
		{"key", "create", "--ws", "shop", "--mode", "prod"}, {"ws", "archive"}, {"draft", "publish", "--ws", "shop"}} {
		f.reset()
		if _, _, err := f.run(t, "", args...); err == nil || len(f.reqs) != 0 {
			t.Errorf("%v: err %v, %d requests", args, err, len(f.reqs))
		}
	}
}

// TestCommandSendsOnlyDeclaredOperations: a command cannot send an
// operation its Calls do not list.
func TestCommandSendsOnlyDeclaredOperations(t *testing.T) {
	f := newFake(t)
	env := map[string]string{mgmtclient.EnvURL: f.URL, mgmtclient.EnvToken: fakeToken}
	s := &session{ctx: context.Background(), io: IO{Getenv: func(k string) string { return env[k] }, Stdout: io.Discard,
		Stderr: io.Discard}, cmd: &Command{Name: "test", Calls: []Call{{"listWorkspaces", "read"}}}}
	if _, err := s.call("createWorkspace", nil, nil, map[string]any{}, nil); err == nil || len(f.reqs) != 0 {
		t.Errorf("undeclared operation sent: %v", err)
	}
	if _, err := s.call("listWorkspaces", nil, nil, nil, nil); err != nil {
		t.Error(err)
	}
}

// TestErrorsAndNoTokenInOutput: an error answer becomes a clear error, and
// the token appears nowhere in what the commands print or return, even
// when the server echoes it.
func TestErrorsAndNoTokenInOutput(t *testing.T) {
	f := newFake(t)
	f.answers["createDocument"] = `{"error":{"code":"insufficient_scope","message":"needs documents:write","details":{"required":"documents:write"}}}`
	f.status["createDocument"] = 403
	_, _, err := f.run(t, "", "doc", "create", "--ws", "shop", "--key", "k", "--name", "n")
	var ae *mgmtclient.APIError
	if err == nil || !strings.Contains(err.Error(), "insufficient_scope") || !strings.Contains(err.Error(), "createDocument") {
		t.Errorf("error %v", err)
	} else if !errors.As(err, &ae) || ae.Status != 403 {
		t.Errorf("error %v is not an APIError 403", err)
	}

	echo := `{"error":{"code":"invalid","message":"Bearer ` + fakeToken + `"}}`
	f.answers["listWorkspaces"], f.status["listWorkspaces"] = echo, 400
	f.answers["getTokenSelf"] = `{"token":{"id":"t1","prefix":"oc_mgmt_xxxxxx","name":"ci"}}`
	runs := [][]string{
		{"ws", "list"},
		{"whoami"},
		{"api", "listWorkspaces"},
		{"api", "getTokenSelf"},
		{"api", "--list"},
		{"api", "listCustomers", "--ws", "shop"},
		{"doc", "create", "--ws", "shop", "--key", "k", "--name", "n"},
		{"draft", "save"},
	}
	for _, args := range runs {
		stdout, stderr, err := f.run(t, "", args...)
		all := stdout + stderr
		if err != nil {
			all += err.Error()
		}
		if strings.Contains(all, fakeToken) {
			t.Errorf("%v: output holds the token:\n%s", args, all)
		}
	}
	// Plain http to a host that is not loopback is refused before anything is sent.
	var out, errb bytes.Buffer
	env := map[string]string{mgmtclient.EnvURL: "http://consent.example.com", mgmtclient.EnvToken: fakeToken}
	err = Run(context.Background(), IO{Stdout: &out, Stderr: &errb, Getenv: func(k string) string { return env[k] }},
		[]string{"whoami"})
	if err == nil || !strings.Contains(err.Error(), "https") || strings.Contains(err.Error()+out.String()+errb.String(), fakeToken) {
		t.Errorf("http: %v", err)
	}
}

func TestPrettyOutputOnTerminal(t *testing.T) {
	f := newFake(t)
	f.answers["listWorkspaces"] = `{"workspaces":[]}`
	var out bytes.Buffer
	env := map[string]string{mgmtclient.EnvURL: f.URL, mgmtclient.EnvToken: fakeToken}
	sio := IO{Stdout: &out, Stderr: io.Discard, Getenv: func(k string) string { return env[k] }, TTY: true}
	if err := Run(context.Background(), sio, []string{"ws", "list"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "{\n  \"workspaces\": []\n}\n" {
		t.Errorf("terminal output %q", out.String())
	}
	out.Reset()
	sio.TTY = false
	if err := Run(context.Background(), sio, []string{"ws", "list"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "{\"workspaces\":[]}\n" {
		t.Errorf("piped output %q", out.String())
	}
}

func wantJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Errorf("body %s: %v", got, err)
		return
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	gb, _ := json.Marshal(g)
	wb, _ := json.Marshal(w)
	if !bytes.Equal(gb, wb) {
		t.Errorf("body %s, want %s", gb, wb)
	}
}

// An empty --scopes, such as an unset variable, must not make a full key.
func TestKeyCreateEmptyScopes(t *testing.T) {
	f := newFake(t)
	for _, v := range []string{"", " ", ","} {
		if _, _, err := f.run(t, "", "key", "create", "--ws", "shop", "--mode", "live", "--scopes", v); err == nil || len(f.calls) != 0 {
			t.Errorf("--scopes %q: err %v, calls %v", v, err, f.calls)
		}
	}
	// --name $NAME --scopes=… with NAME unset.
	if _, _, err := f.run(t, "", "key", "create", "--ws", "shop", "--mode", "live", "--name", "--scopes=documents:list"); err == nil || len(f.calls) != 0 {
		t.Errorf("scopes taken as the name: err %v, calls %v", err, f.calls)
	}
}
