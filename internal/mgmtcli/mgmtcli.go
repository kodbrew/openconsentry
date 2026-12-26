// Package mgmtcli holds the openconsentry commands that call the management
// API (/api/v1) of a running server over HTTP: the generic runner
// `openconsentry api <operationId>` and short commands for common flows.
//
// They are separate from the server's own commands (serve, migrate, token …),
// which work on the database directly. These need only OC_API_URL and a
// management token in OC_MGMT_TOKEN.
package mgmtcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/kodbrew/openconsentry/internal/mgmtclient"
)

// IO is what a command reads and writes.
type IO struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Getenv         func(string) string
	// TTY makes JSON output indented.
	TTY     bool
	Version string
	// Transport replaces the HTTP transport, for tests.
	Transport http.RoundTripper
}

// StdIO is the process's own input, output and environment.
func StdIO(version string) IO {
	tty := false
	if fi, err := os.Stdout.Stat(); err == nil {
		tty = fi.Mode()&os.ModeCharDevice != 0
	}
	return IO{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv, TTY: tty, Version: version}
}

// Call is one operation a command sends, with the scope the OpenAPI
// document gives it. TestShortCommandsMatchSpec checks both.
type Call struct {
	Op, Scope string
}

// Command is one management API command.
type Command struct {
	// Name is how it is typed, for example "draft save".
	Name  string
	Usage string
	// Calls are every operation the command may send; a command that sends
	// one not listed here fails.
	Calls []Call
	run   func(s *session, args []string) error
}

// Commands lists the short commands; `api` reaches every other operation.
var Commands = []Command{
	{Name: "whoami", Usage: "whoami", Calls: []Call{{"getTokenSelf", "any"}}, run: whoami},

	{Name: "ws create", Usage: "ws create --slug SLUG --name NAME [--default-language en] [--languages en,tr]",
		Calls: []Call{{"createWorkspace", "workspaces:write"}}, run: wsCreate},
	{Name: "ws list", Usage: "ws list", Calls: []Call{{"listWorkspaces", "read"}}, run: wsList},
	{Name: "ws archive", Usage: "ws archive --ws SLUG [--restore]",
		Calls: []Call{{"archiveWorkspace", "workspaces:write"}}, run: wsArchive},

	{Name: "doc create", Usage: "doc create --ws SLUG --key KEY --name NAME [--kind K] [--description D] [--category consent|contract|notice]",
		Calls: []Call{{"createDocument", "documents:write"}}, run: docCreate},
	{Name: "doc list", Usage: "doc list --ws SLUG [--archived]", Calls: []Call{{"listDocuments", "read"}}, run: docList},

	{Name: "draft save", Usage: "draft save --ws SLUG --doc ID --lang tr --html-file FILE [--title T] [--summary S]",
		Calls: []Call{{"startDraft", "documents:write"}, {"getDocumentVersion", "read"}, {"saveDraft", "documents:write"}},
		run:   draftSave},
	{Name: "draft publish", Usage: "draft publish --ws SLUG --doc ID [--effective-at 2027-01-01T00:00:00Z]",
		Calls: []Call{{"getDocument", "read"}, {"publishDraft", "documents:publish"}}, run: draftPublish},

	{Name: "gate apply", Usage: "gate apply --ws SLUG --file gate.json",
		Calls: []Call{{"listGates", "read"}, {"createGate", "gates:write"}, {"updateGate", "gates:write"}}, run: gateApply},

	{Name: "key create", Usage: "key create --ws SLUG --mode live|test [--name N] [--scopes A,B]",
		Calls: []Call{{"createKey", "keys:write"}}, run: keyCreate},
	{Name: "key revoke", Usage: "key revoke --ws SLUG --id ID", Calls: []Call{{"revokeKey", "keys:write"}}, run: keyRevoke},

	{Name: "audit list", Usage: "audit list --ws SLUG [--before ENTRY_ID]", Calls: []Call{{"listAudit", "audit:read"}}, run: auditList},
}

// Groups are the first words of the management API commands, plus api.
func Groups() []string {
	seen := map[string]bool{"api": true}
	out := []string{"api"}
	for _, c := range Commands {
		g, _, _ := strings.Cut(c.Name, " ")
		if !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	return out
}

// Is reports whether name is the first word of a management API command.
func Is(name string) bool {
	for _, g := range Groups() {
		if g == name {
			return true
		}
	}
	return false
}

// Usage is the usage text of the management API commands.
func Usage() string {
	var b strings.Builder
	b.WriteString("  openconsentry api <operationId> [--ws SLUG] [--id ID] [--param name=value]... [--query k=v]... [--body @file.json|-|JSON]\n")
	b.WriteString("  openconsentry api --list\n")
	for _, c := range Commands {
		b.WriteString("  openconsentry " + c.Usage + "\n")
	}
	return b.String()
}

// Run runs a management API command; args start with its first word.
func Run(ctx context.Context, sio IO, args []string) error {
	if len(args) == 0 {
		return errors.New("usage:\n" + Usage())
	}
	if args[0] == "api" {
		return runAPI(ctx, sio, args[1:])
	}
	if len(args) >= 2 {
		for i := range Commands {
			if Commands[i].Name == args[0]+" "+args[1] {
				return Commands[i].run(&session{ctx: ctx, io: sio, cmd: &Commands[i]}, args[2:])
			}
		}
	}
	for i := range Commands {
		if Commands[i].Name == args[0] {
			return Commands[i].run(&session{ctx: ctx, io: sio, cmd: &Commands[i]}, args[1:])
		}
	}
	var b strings.Builder
	for _, c := range Commands {
		if strings.HasPrefix(c.Name, args[0]+" ") {
			b.WriteString("  openconsentry " + c.Usage + "\n")
		}
	}
	return errors.New("usage:\n" + b.String())
}

// session is one command's run.
type session struct {
	ctx       context.Context
	io        IO
	cmd       *Command // nil for the generic runner
	allowHTTP bool
	client    *mgmtclient.Client
}

// flags starts a command's flag set with the flags every command has.
func (s *session) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(s.io.Stderr)
	fs.BoolVar(&s.allowHTTP, "allow-http", false, "accept a plain http "+mgmtclient.EnvURL+" that is not a loopback address")
	return fs
}

// parse parses the flags and refuses stray arguments.
func (s *session) parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return nil
}

func (s *session) connect() error {
	if s.client != nil {
		return nil
	}
	c, err := mgmtclient.FromEnv(s.io.Getenv, mgmtclient.Options{AllowHTTP: s.allowHTTP,
		UserAgent: "openconsentry-cli/" + s.io.Version, Transport: s.io.Transport})
	if err != nil {
		return err
	}
	s.client = c
	return nil
}

// send calls one operation of the document.
func (s *session) send(op mgmtclient.Operation, path map[string]string, query url.Values, body []byte) (*mgmtclient.Response, error) {
	if err := op.TokenCallable(); err != nil {
		return nil, err
	}
	p, err := op.FillPath(path)
	if err != nil {
		return nil, err
	}
	if err := s.connect(); err != nil {
		return nil, err
	}
	resp, err := s.client.Do(s.ctx, mgmtclient.Request{Method: op.Method, Path: p, Query: query, Body: body, Create: op.Create})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op.ID, err)
	}
	return resp, nil
}

// call sends an operation that the command lists in its Calls, with body
// marshalled to JSON when not nil, and decodes the answer into out when not
// nil.
func (s *session) call(opID string, path map[string]string, query url.Values, body, out any) (*mgmtclient.Response, error) {
	if s.cmd != nil && !s.cmd.declares(opID) {
		return nil, fmt.Errorf("internal error: %q sends %s, which its Calls do not list", s.cmd.Name, opID)
	}
	op, err := mgmtclient.Lookup(opID)
	if err != nil {
		return nil, err
	}
	var raw []byte
	if body != nil {
		if raw, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	resp, err := s.send(op, path, query, raw)
	if err != nil {
		return nil, err
	}
	if out != nil {
		if err := json.Unmarshal(resp.Body, out); err != nil {
			return nil, fmt.Errorf("%s: reading the answer: %w", opID, err)
		}
	}
	return resp, nil
}

func (c *Command) declares(opID string) bool {
	for _, k := range c.Calls {
		if k.Op == opID {
			return true
		}
	}
	return false
}

// print writes an answer: indented JSON on a terminal, as received otherwise.
func (s *session) print(raw []byte) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil
	}
	if s.io.TTY && json.Valid(raw) {
		var b bytes.Buffer
		if err := json.Indent(&b, raw, "", "  "); err == nil {
			raw = b.Bytes()
		}
	}
	_, err := fmt.Fprintf(s.io.Stdout, "%s\n", raw)
	return err
}

// required fails when a required flag was left empty.
func required(pairs ...string) error {
	for i := 0; i+1 < len(pairs); i += 2 {
		if strings.TrimSpace(pairs[i+1]) == "" {
			return fmt.Errorf("--%s is required", pairs[i])
		}
	}
	return nil
}

// splitList reads a comma-separated flag value.
func splitList(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
