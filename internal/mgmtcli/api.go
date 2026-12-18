package mgmtcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/kodbrew/openconsentry/internal/mgmtclient"
)

// pairs is a repeatable name=value flag.
type pairs []string

func (p *pairs) String() string     { return strings.Join(*p, " ") }
func (p *pairs) Set(v string) error { *p = append(*p, v); return nil }

func (p pairs) each(flagName string, fn func(k, v string) error) error {
	for _, kv := range p {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return fmt.Errorf("--%s %q: use name=value", flagName, kv)
		}
		if err := fn(k, v); err != nil {
			return err
		}
	}
	return nil
}

// runAPI is `openconsentry api`: any token-callable operation of the
// embedded OpenAPI document, by its operationId.
func runAPI(ctx context.Context, sio IO, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "-help" {
		return errors.New("usage:\n  openconsentry api <operationId> [--ws SLUG] [--id ID] [--param name=value]... [--query k=v]... [--body @file.json|-|JSON]\n  openconsentry api --list")
	}
	if args[0] == "--list" || args[0] == "-list" {
		return listOps(sio.Stdout)
	}
	if strings.HasPrefix(args[0], "-") {
		return errors.New("the operationId comes first: openconsentry api <operationId> [flags]; see openconsentry api --list")
	}
	op, err := mgmtclient.Lookup(args[0])
	if err != nil {
		return err
	}
	if err := op.TokenCallable(); err != nil {
		return err
	}
	s := &session{ctx: ctx, io: sio}
	fs := s.flags("api " + op.ID)
	ws := fs.String("ws", "", "workspace slug, for {ws}")
	id := fs.String("id", "", "id, for {id}")
	var params, query pairs
	fs.Var(&params, "param", "another path parameter, name=value (repeatable)")
	fs.Var(&query, "query", "a query parameter, name=value (repeatable)")
	bodyArg := fs.String("body", "", "request body: @file.json, - for standard input, or JSON")
	if err := s.parse(fs, args[1:]); err != nil {
		return err
	}

	path := map[string]string{}
	if *ws != "" {
		path["ws"] = *ws
	}
	if *id != "" {
		path["id"] = *id
	}
	if err := params.each("param", func(k, v string) error {
		if _, dup := path[k]; dup {
			return fmt.Errorf("path parameter %q given twice", k)
		}
		path[k] = v
		return nil
	}); err != nil {
		return err
	}
	q := url.Values{}
	if err := query.each("query", func(k, v string) error {
		if !slices.Contains(op.QueryParams, k) {
			known := "none"
			if len(op.QueryParams) > 0 {
				known = strings.Join(op.QueryParams, ", ")
			}
			return fmt.Errorf("%s has no query parameter %q (it has: %s)", op.ID, k, known)
		}
		q.Add(k, v)
		return nil
	}); err != nil {
		return err
	}

	var body []byte
	switch {
	case *bodyArg != "" && !op.HasBody:
		return fmt.Errorf("%s takes no request body", op.ID)
	case *bodyArg != "":
		if body, err = readBody(*bodyArg, sio.Stdin); err != nil {
			return err
		}
	case op.BodyRequired:
		return fmt.Errorf("%s needs a request body: --body @file.json, --body - (standard input) or --body '{…}'", op.ID)
	}

	resp, err := s.send(op, path, q, body)
	if err != nil {
		return err
	}
	return s.print(resp.Body)
}

// readBody reads --body: @file, - for standard input, or the JSON itself.
func readBody(arg string, stdin io.Reader) ([]byte, error) {
	var raw []byte
	var err error
	switch {
	case arg == "-":
		raw, err = io.ReadAll(io.LimitReader(stdin, 8<<20))
	case strings.HasPrefix(arg, "@"):
		raw, err = os.ReadFile(arg[1:])
	default:
		raw = []byte(arg)
	}
	if err != nil {
		return nil, fmt.Errorf("--body: %w", err)
	}
	if !json.Valid(raw) {
		return nil, errors.New("--body is not valid JSON")
	}
	return raw, nil
}

// listOps prints the operations a token may call.
func listOps(w io.Writer) error {
	ops, err := mgmtclient.Operations()
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "OPERATION\tMETHOD\tPATH\tSCOPE")
	for _, op := range ops {
		if op.TokenCallable() != nil {
			continue
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", op.ID, op.Method, op.Path, op.Scope)
	}
	return tw.Flush()
}
