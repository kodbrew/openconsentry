package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kodbrew/openconsentry/internal/mgmtcli"
	"github.com/kodbrew/openconsentry/internal/mgmtclient"
	"github.com/kodbrew/openconsentry/internal/store"
)

// TestCLIProvisioning runs the management API commands of the command line
// against a real server: the provisioning flow of docs/reference/management-api.md
// with an instance token.
func TestCLIProvisioning(t *testing.T) {
	e := newEnv(t)
	secret, _ := e.mgmtToken(nil, store.ScopeRead, store.ScopeWorkspacesWrite, store.ScopeDocumentsWrite,
		store.ScopeDocumentsPublish, store.ScopeGatesWrite, store.ScopeKeysWrite, store.ScopeAuditRead)
	env := map[string]string{mgmtclient.EnvURL: e.srv.URL, mgmtclient.EnvToken: secret}
	dir := t.TempDir()

	run := func(args ...string) map[string]any {
		t.Helper()
		var out, errb bytes.Buffer
		err := mgmtcli.Run(context.Background(), mgmtcli.IO{Stdout: &out, Stderr: &errb,
			Getenv: func(k string) string { return env[k] }, Version: "test"}, args)
		if strings.Contains(out.String()+errb.String(), secret) || (err != nil && strings.Contains(err.Error(), secret)) {
			t.Fatalf("%v: the token appears in the output", args)
		}
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, errb.String())
		}
		var m map[string]any
		if err := json.Unmarshal(out.Bytes(), &m); err != nil {
			t.Fatalf("%v: output %q: %v", args, out.String(), err)
		}
		return m
	}
	file := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	who := run("whoami")
	if tok, _ := who["token"].(map[string]any); tok["workspace_id"] != nil {
		t.Fatalf("whoami: %v", who)
	}
	run("ws", "create", "--slug", "shop", "--name", "Shop", "--default-language", "en", "--languages", "en,tr")
	if wss := run("ws", "list")["workspaces"].([]any); len(wss) != 1 {
		t.Fatalf("ws list: %v", wss)
	}
	doc := run("doc", "create", "--ws", "shop", "--key", "terms", "--name", "Terms of use")
	id := doc["id"].(string)

	run("draft", "save", "--ws", "shop", "--doc", id, "--lang", "en", "--title", "Terms",
		"--html-file", file("en.html", "<p>English</p>"))
	saved := run("draft", "save", "--ws", "shop", "--doc", id, "--lang", "tr", "--title", "Koşullar",
		"--html-file", file("tr.html", "<p>Türkçe</p>"))
	if cs := saved["contents"].([]any); len(cs) != 2 {
		t.Fatalf("the second language replaced the first: %v", cs)
	}
	// A second save of one language keeps the other and its title.
	saved = run("draft", "save", "--ws", "shop", "--doc", id, "--lang", "en", "--html-file", file("en2.html", "<p>English 2</p>"))
	langs := map[string]string{}
	for _, c := range saved["contents"].([]any) {
		c := c.(map[string]any)
		langs[c["language"].(string)] = c["title"].(string) + " " + c["body_html"].(string)
	}
	if langs["en"] != "Terms <p>English 2</p>" || langs["tr"] != "Koşullar <p>Türkçe</p>" {
		t.Fatalf("contents %v", langs)
	}
	pub := run("draft", "publish", "--ws", "shop", "--doc", id)
	if pub["status"] != "published" {
		t.Fatalf("publish: %v", pub)
	}

	gate := file("gate.json", `{"key":"signup","name":"Sign-up","documents":[{"document_id":"`+id+`","required":true}]}`)
	g1 := run("gate", "apply", "--ws", "shop", "--file", gate)
	file("gate.json", `{"key":"signup","name":"Sign-up form","documents":[{"document_id":"`+id+`","required":true}]}`)
	g2 := run("gate", "apply", "--ws", "shop", "--file", gate)
	if g1["id"] != g2["id"] || g2["name"] != "Sign-up form" {
		t.Fatalf("gate apply did not update in place: %v / %v", g1, g2)
	}

	k := run("key", "create", "--ws", "shop", "--mode", "live", "--name", "shop backend")
	if s, _ := k["secret"].(string); !strings.HasPrefix(s, "oc_live_") {
		t.Fatalf("key create: no secret")
	}
	run("key", "revoke", "--ws", "shop", "--id", k["key"].(map[string]any)["id"].(string))

	audit := run("audit", "list", "--ws", "shop")["entries"].([]any)
	actions := map[string]bool{}
	for _, a := range audit {
		actions[a.(map[string]any)["action"].(string)] = true
	}
	for _, want := range []string{"workspace.created", "document.created", "draft.saved", "version.published", "gate.created",
		"gate.updated", "api_key.created", "api_key.revoked"} {
		if !actions[want] {
			t.Errorf("audit lacks %s: %v", want, actions)
		}
	}
	if d := run("api", "getDocument", "--ws", "shop", "--id", id, "--query", "mode=test"); len(d["versions"].([]any)) != 1 {
		t.Fatalf("api getDocument: %v", d)
	}
	run("ws", "archive", "--ws", "shop")

	// A scope the token lacks is a clear error.
	var errb bytes.Buffer
	err := mgmtcli.Run(context.Background(), mgmtcli.IO{Stdout: &errb, Stderr: &errb,
		Getenv: func(k string) string { return env[k] }}, []string{"api", "updateSettings", "--ws", "shop", "--body", "{}"})
	if err == nil || !strings.Contains(err.Error(), "insufficient_scope") || strings.Contains(err.Error(), secret) {
		t.Fatalf("missing scope: %v", err)
	}
}
