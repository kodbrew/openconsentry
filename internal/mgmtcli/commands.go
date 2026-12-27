package mgmtcli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

func whoami(s *session, args []string) error {
	if err := s.parse(s.flags("whoami"), args); err != nil {
		return err
	}
	resp, err := s.call("getTokenSelf", nil, nil, nil, nil)
	if err != nil {
		return err
	}
	return s.print(resp.Body)
}

// ---- workspaces ----

func wsCreate(s *session, args []string) error {
	fs := s.flags("ws create")
	slug := fs.String("slug", "", "workspace slug (1-40 lowercase letters, digits or dashes)")
	name := fs.String("name", "", "workspace name")
	lang := fs.String("default-language", "", "default language, a two-letter code")
	langs := fs.String("languages", "", "comma-separated languages")
	if err := s.parse(fs, args); err != nil {
		return err
	}
	if err := required("slug", *slug, "name", *name); err != nil {
		return err
	}
	body := map[string]any{"slug": *slug, "name": *name}
	if *lang != "" {
		body["default_language"] = *lang
	}
	if l := splitList(*langs); len(l) > 0 {
		body["languages"] = l
	}
	resp, err := s.call("createWorkspace", nil, nil, body, nil)
	if err != nil {
		return err
	}
	return s.print(resp.Body)
}

func wsList(s *session, args []string) error {
	if err := s.parse(s.flags("ws list"), args); err != nil {
		return err
	}
	resp, err := s.call("listWorkspaces", nil, nil, nil, nil)
	if err != nil {
		return err
	}
	return s.print(resp.Body)
}

func wsArchive(s *session, args []string) error {
	fs := s.flags("ws archive")
	ws := fs.String("ws", "", "workspace slug")
	restore := fs.Bool("restore", false, "restore an archived workspace instead")
	if err := s.parse(fs, args); err != nil {
		return err
	}
	if err := required("ws", *ws); err != nil {
		return err
	}
	resp, err := s.call("archiveWorkspace", map[string]string{"ws": *ws}, nil, map[string]any{"archived": !*restore}, nil)
	if err != nil {
		return err
	}
	return s.print(resp.Body)
}

// ---- documents ----

func docCreate(s *session, args []string) error {
	fs := s.flags("doc create")
	ws := fs.String("ws", "", "workspace slug")
	key := fs.String("key", "", "document key; it never changes")
	name := fs.String("name", "", "document name")
	kind := fs.String("kind", "", "document kind")
	desc := fs.String("description", "", "description")
	category := fs.String("category", "", "consent, contract or notice; needs documents:publish")
	if err := s.parse(fs, args); err != nil {
		return err
	}
	if err := required("ws", *ws, "key", *key, "name", *name); err != nil {
		return err
	}
	body := map[string]any{"key": *key, "name": *name}
	for k, v := range map[string]string{"kind": *kind, "description": *desc, "category": *category} {
		if v != "" {
			body[k] = v
		}
	}
	resp, err := s.call("createDocument", map[string]string{"ws": *ws}, nil, body, nil)
	if err != nil {
		return err
	}
	return s.print(resp.Body)
}

func docList(s *session, args []string) error {
	fs := s.flags("doc list")
	ws := fs.String("ws", "", "workspace slug")
	archived := fs.Bool("archived", false, "list the archived documents instead")
	if err := s.parse(fs, args); err != nil {
		return err
	}
	if err := required("ws", *ws); err != nil {
		return err
	}
	var q url.Values
	if *archived {
		q = url.Values{"archived": {"1"}}
	}
	resp, err := s.call("listDocuments", map[string]string{"ws": *ws}, q, nil, nil)
	if err != nil {
		return err
	}
	return s.print(resp.Body)
}

// ---- drafts ----

type version struct {
	Number        int    `json:"number"`
	Status        string `json:"status"`
	Revision      int    `json:"revision"`
	ChangeSummary string `json:"change_summary"`
}

type content struct {
	Language string `json:"language"`
	Title    string `json:"title"`
	BodyHTML string `json:"body_html"`
}

// draftSave writes one language of the draft and keeps the others: it opens
// the draft (or takes the open one), reads its texts and revision, and saves
// them back with this language replaced.
func draftSave(s *session, args []string) error {
	fs := s.flags("draft save")
	ws := fs.String("ws", "", "workspace slug")
	doc := fs.String("doc", "", "document id")
	lang := fs.String("lang", "", "language of the text, a two-letter code")
	file := fs.String("html-file", "", "file with the text as HTML")
	title := fs.String("title", "", "title in this language; kept from the draft when not given")
	summary := fs.String("summary", "", "change summary; kept from the draft when not given")
	if err := s.parse(fs, args); err != nil {
		return err
	}
	if err := required("ws", *ws, "doc", *doc, "lang", *lang, "html-file", *file); err != nil {
		return err
	}
	html, err := os.ReadFile(*file)
	if err != nil {
		return fmt.Errorf("--html-file: %w", err)
	}
	path := map[string]string{"ws": *ws, "id": *doc}

	var draft version
	if _, err := s.call("startDraft", path, nil, nil, &draft); err != nil {
		return err
	}
	var cur struct {
		Contents []content `json:"contents"`
	}
	if _, err := s.call("getDocumentVersion", map[string]string{"ws": *ws, "id": *doc, "n": strconv.Itoa(draft.Number)},
		nil, nil, &cur); err != nil {
		return err
	}
	l := strings.ToLower(strings.TrimSpace(*lang))
	contents := make([]content, 0, len(cur.Contents)+1)
	found := false
	for _, c := range cur.Contents {
		if c.Language == l {
			found = true
			c.BodyHTML = string(html)
			if *title != "" {
				c.Title = *title
			}
		}
		contents = append(contents, c)
	}
	if !found {
		if *title == "" {
			return fmt.Errorf("the draft has no %q text yet: give its --title", l)
		}
		contents = append(contents, content{Language: l, Title: *title, BodyHTML: string(html)})
	}
	cs := draft.ChangeSummary
	if *summary != "" {
		cs = *summary
	}
	resp, err := s.call("saveDraft", path, nil,
		map[string]any{"revision": draft.Revision, "change_summary": cs, "contents": contents}, nil)
	if err != nil {
		return err
	}
	return s.print(resp.Body)
}

// draftPublish publishes the open draft at its current revision.
func draftPublish(s *session, args []string) error {
	fs := s.flags("draft publish")
	ws := fs.String("ws", "", "workspace slug")
	doc := fs.String("doc", "", "document id")
	eff := fs.String("effective-at", "", "when the version takes effect, RFC 3339; now when not given")
	if err := s.parse(fs, args); err != nil {
		return err
	}
	if err := required("ws", *ws, "doc", *doc); err != nil {
		return err
	}
	body := map[string]any{}
	if *eff != "" {
		t, err := time.Parse(time.RFC3339, *eff)
		if err != nil {
			return fmt.Errorf("--effective-at %q: use RFC 3339, for example 2027-01-01T00:00:00Z", *eff)
		}
		body["effective_at"] = t.UTC().Format(time.RFC3339)
	}
	path := map[string]string{"ws": *ws, "id": *doc}
	var d struct {
		Versions []version `json:"versions"`
	}
	if _, err := s.call("getDocument", path, nil, nil, &d); err != nil {
		return err
	}
	var draft *version
	for i := range d.Versions {
		if d.Versions[i].Status == "draft" {
			draft = &d.Versions[i]
		}
	}
	if draft == nil {
		return errors.New("the document has no draft to publish; write one with `openconsentry draft save`")
	}
	body["revision"] = draft.Revision
	resp, err := s.call("publishDraft", path, nil, body, nil)
	if err != nil {
		return err
	}
	return s.print(resp.Body)
}

// ---- gates ----

// gateApply creates the gate in the file, or replaces it when a gate with
// its key exists.
func gateApply(s *session, args []string) error {
	fs := s.flags("gate apply")
	ws := fs.String("ws", "", "workspace slug")
	file := fs.String("file", "", "gate as JSON: key, name, description, documents, require_scroll_to_end")
	if err := s.parse(fs, args); err != nil {
		return err
	}
	if err := required("ws", *ws, "file", *file); err != nil {
		return err
	}
	raw, err := os.ReadFile(*file)
	if err != nil {
		return fmt.Errorf("--file: %w", err)
	}
	var in map[string]any
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("--file: %w", err)
	}
	key, _ := in["key"].(string)
	if key == "" {
		return errors.New("--file: the gate needs a \"key\"")
	}
	var list struct {
		Gates []struct {
			ID  string `json:"id"`
			Key string `json:"key"`
		} `json:"gates"`
	}
	if _, err := s.call("listGates", map[string]string{"ws": *ws}, nil, nil, &list); err != nil {
		return err
	}
	for _, g := range list.Gates {
		if g.Key == key {
			resp, err := s.call("updateGate", map[string]string{"ws": *ws, "id": g.ID}, nil, in, nil)
			if err != nil {
				return err
			}
			fmt.Fprintf(s.io.Stderr, "Updated gate %s.\n", key)
			return s.print(resp.Body)
		}
	}
	resp, err := s.call("createGate", map[string]string{"ws": *ws}, nil, in, nil)
	if err != nil {
		return err
	}
	fmt.Fprintf(s.io.Stderr, "Created gate %s.\n", key)
	return s.print(resp.Body)
}

// ---- keys ----

func keyCreate(s *session, args []string) error {
	fs := s.flags("key create")
	ws := fs.String("ws", "", "workspace slug")
	mode := fs.String("mode", "", "live or test")
	name := fs.String("name", "", "key name")
	scopes := fs.String("scopes", "", "comma-separated scopes of a limited key; without it the key is a full application key")
	if err := s.parse(fs, args); err != nil {
		return err
	}
	if err := required("ws", *ws, "mode", *mode); err != nil {
		return err
	}
	if *mode != "live" && *mode != "test" {
		return fmt.Errorf("--mode %q: use live or test", *mode)
	}
	if strings.HasPrefix(*name, "-") {
		// --name $NAME --scopes=… with NAME unset takes the scopes as the
		// name, and the key would be a full one.
		return fmt.Errorf("--name %q looks like a flag: is the name missing?", *name)
	}
	body := map[string]any{"mode": *mode}
	if *name != "" {
		body["name"] = *name
	}
	limited, kind := false, "a full application key"
	fs.Visit(func(f *flag.Flag) { limited = limited || f.Name == "scopes" })
	if limited {
		// An empty --scopes (an unset variable, say) must not make a full key.
		var list []string
		for _, sc := range strings.Split(*scopes, ",") {
			if sc = strings.TrimSpace(sc); sc != "" {
				list = append(list, sc)
			}
		}
		if len(list) == 0 {
			return errors.New("--scopes is empty: list at least one scope, or leave the flag out for a full key")
		}
		body["purpose"], body["scopes"] = "scoped", list
		kind = "a key limited to " + strings.Join(list, ", ")
	}
	resp, err := s.call("createKey", map[string]string{"ws": *ws}, nil, body, nil)
	if err != nil {
		return err
	}
	fmt.Fprintf(s.io.Stderr, "Created %s.\n", kind)
	fmt.Fprintln(s.io.Stderr, "The key's secret is shown once, under \"secret\"; store it now.")
	return s.print(resp.Body)
}

func keyRevoke(s *session, args []string) error {
	fs := s.flags("key revoke")
	ws := fs.String("ws", "", "workspace slug")
	id := fs.String("id", "", "key id")
	if err := s.parse(fs, args); err != nil {
		return err
	}
	if err := required("ws", *ws, "id", *id); err != nil {
		return err
	}
	resp, err := s.call("revokeKey", map[string]string{"ws": *ws, "id": *id}, nil, nil, nil)
	if err != nil {
		return err
	}
	return s.print(resp.Body)
}

// ---- audit ----

func auditList(s *session, args []string) error {
	fs := s.flags("audit list")
	ws := fs.String("ws", "", "workspace slug")
	before := fs.Int64("before", 0, "list entries before this entry id (paging)")
	if err := s.parse(fs, args); err != nil {
		return err
	}
	if err := required("ws", *ws); err != nil {
		return err
	}
	var q url.Values
	if *before > 0 {
		q = url.Values{"before": {strconv.FormatInt(*before, 10)}}
	}
	resp, err := s.call("listAudit", map[string]string{"ws": *ws}, q, nil, nil)
	if err != nil {
		return err
	}
	return s.print(resp.Body)
}
