//go:build integration

package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

// contract holds openapi.yaml as one JSON-schema resource, so responses can be checked against the
// schemas it declares (OpenAPI 3.1 schemas are JSON Schema 2020-12).
type contract struct {
	t    *testing.T
	doc  map[string]any
	comp *jsonschema.Compiler
}

func loadContract(t *testing.T) *contract {
	var doc map[string]any
	if err := yaml.Unmarshal(openapiYAML, &doc); err != nil {
		t.Fatalf("openapi.yaml: %v", err)
	}
	js, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(js))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("spec.json", inst); err != nil {
		t.Fatal(err)
	}
	return &contract{t, doc, c}
}

func at(v any, keys ...string) any {
	for _, k := range keys {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

func ptr(parts ...string) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString("/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(p))
	}
	return b.String()
}

// responseSchema returns the JSON pointer of the JSON schema for method+path+status, "" for a body-less
// response, and ok=false when the status is not declared for that operation.
func (c *contract) responseSchema(path, method string, status int) (pointer string, ok bool) {
	base := ptr("paths", path, strings.ToLower(method), "responses", fmt.Sprint(status))
	resp := at(c.doc, "paths", path, strings.ToLower(method), "responses", fmt.Sprint(status))
	if resp == nil {
		return "", false
	}
	if ref, _ := at(resp, "$ref").(string); ref != "" { // "#/components/responses/X"
		base = strings.TrimPrefix(ref, "#")
		resp = at(c.doc, strings.Split(strings.TrimPrefix(base, "/"), "/")...)
	}
	for _, ct := range []string{"application/json"} {
		if at(resp, "content", ct, "schema") != nil {
			return base + "/content/" + strings.ReplaceAll(ct, "/", "~1") + "/schema", true
		}
	}
	return "", true
}

func (c *contract) validate(pointer string, body []byte) error {
	sch, err := c.comp.Compile("spec.json#" + pointer)
	if err != nil {
		return err
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("body is not JSON: %w", err)
	}
	return sch.Validate(inst)
}

// Every route the server registers is in openapi.yaml, and every path in openapi.yaml is a route.
func TestOpenAPICoversEveryRoute(t *testing.T) {
	e := newEnv(t, nil)
	c := loadContract(t)
	routes := map[string]bool{}
	err := chi.Walk(e.handler.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes[strings.ToLower(method)+" "+strings.TrimSuffix(route, "/")] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	spec := map[string]bool{}
	for p, ops := range c.doc["paths"].(map[string]any) {
		for m := range ops.(map[string]any) {
			if m != "parameters" {
				spec[m+" "+p] = true
			}
		}
	}
	var diff []string
	for r := range routes {
		if !spec[r] {
			diff = append(diff, "route missing from openapi.yaml: "+r)
		}
	}
	for r := range spec {
		if !routes[r] {
			diff = append(diff, "openapi.yaml path with no route: "+r)
		}
	}
	sort.Strings(diff)
	if len(diff) > 0 {
		t.Fatal(strings.Join(diff, "\n"))
	}
}

// Real responses match the schemas in openapi.yaml, and carry only declared status codes.
func TestResponsesMatchOpenAPI(t *testing.T) {
	a := analyzed(t)
	c := loadContract(t)
	_, evidenceID := a.model()
	_, db := a.do("GET", "/api/projects/"+a.pid+"/documents", a.token, nil)
	var dp struct{ Items []struct{ ID string } }
	json.Unmarshal(db, &dp)
	doc := dp.Items[0].ID

	call := func(method, specPath, real, token string, body any, want int) []byte {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, a.srv.URL+real, rd)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s: status %d, want %d: %s", method, real, resp.StatusCode, want, b)
		}
		if resp.Header.Get("X-Request-Id") == "" {
			t.Errorf("%s %s: no X-Request-Id", method, real)
		}
		pointer, declared := c.responseSchema(specPath, method, resp.StatusCode)
		if !declared {
			t.Fatalf("%s %s answered %d, which openapi.yaml does not declare", method, specPath, resp.StatusCode)
		}
		if pointer != "" {
			if err := c.validate(pointer, b); err != nil {
				t.Errorf("%s %s (%d) does not match openapi.yaml: %v\n%s", method, real, resp.StatusCode, err, b)
			}
		}
		return b
	}
	P := "/api/projects/" + a.pid
	tok := a.token
	call("GET", "/healthz", "/healthz", "", nil, 200)
	call("POST", "/api/auth/register", "/api/auth/register", "", map[string]string{"email": "contract@example.com", "password": "correct-horse-battery"}, 201)
	call("POST", "/api/auth/login", "/api/auth/login", "", map[string]string{"email": "contract@example.com", "password": "correct-horse-battery"}, 200)
	call("POST", "/api/auth/login", "/api/auth/login", "", map[string]string{"email": "contract@example.com", "password": "wrong-password-here"}, 401)
	call("GET", "/api/me", "/api/me", tok, nil, 200)
	call("GET", "/api/me", "/api/me", "", nil, 401)
	call("GET", "/api/projects", "/api/projects", tok, nil, 200)
	call("POST", "/api/projects", "/api/projects", tok, map[string]string{"name": "second"}, 201)
	call("GET", "/api/projects/{id}", P, tok, nil, 200)
	call("GET", "/api/projects/{id}", "/api/projects/00000000-0000-0000-0000-000000000000", tok, nil, 404)
	call("GET", "/api/projects", "/api/projects?cursor=!!", tok, nil, 400)
	call("GET", "/api/projects", "/api/projects?limit=0", tok, nil, 400)
	call("GET", "/api/projects/{id}/documents", P+"/documents", tok, nil, 200)
	call("GET", "/api/documents/{id}/chunks", "/api/documents/"+doc+"/chunks", tok, nil, 200)
	call("GET", "/api/projects/{id}/analyses", P+"/analyses", tok, nil, 200)
	call("POST", "/api/projects/{id}/analyses", "/api/projects/00000000-0000-0000-0000-000000000000/analyses", tok, nil, 404)
	call("GET", "/api/projects/{id}/model", P+"/model", tok, nil, 200)
	call("GET", "/api/projects/{id}/model", P+"/model?version=0", tok, nil, 400)
	call("GET", "/api/projects/{id}/model/diff", P+"/model/diff?from=1&to=1", tok, nil, 200)
	call("GET", "/api/projects/{id}/model/entities/count", P+"/model/entities/count", tok, nil, 200)
	call("GET", "/api/projects/{id}/gaps", P+"/gaps", tok, nil, 200)
	call("GET", "/api/projects/{id}/overrides", P+"/overrides", tok, nil, 200)
	call("PUT", "/api/projects/{id}/overrides", P+"/overrides", tok, map[string]string{"subject_type": "entity", "name": "Vendor", "action": "confirm"}, 200)
	call("GET", "/api/projects/{id}/overrides/history", P+"/overrides/history", tok, nil, 200)
	call("POST", "/api/projects/{id}/overrides/undo", P+"/overrides/undo", tok, nil, 200)
	call("GET", "/api/projects/{id}/usage", P+"/usage", tok, nil, 200)
	call("GET", "/api/evidence/{id}", "/api/evidence/"+evidenceID, tok, nil, 200)
	call("GET", "/api/projects/{id}/artifacts", P+"/artifacts", tok, nil, 200)
	call("GET", "/api/skills", "/api/skills", tok, nil, 200)
	call("GET", "/api/openapi.yaml", "/api/openapi.yaml", "", nil, 200)
}

func TestModelETagAndPaging(t *testing.T) {
	a := analyzed(t)
	req := func(path, inm string) *http.Response {
		r, _ := http.NewRequest("GET", a.srv.URL+path, nil)
		r.Header.Set("Authorization", "Bearer "+a.token)
		if inm != "" {
			r.Header.Set("If-None-Match", inm)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	first := req("/api/projects/"+a.pid+"/model?version=1", "")
	first.Body.Close()
	etag := first.Header.Get("ETag")
	if first.StatusCode != 200 || etag == "" {
		t.Fatalf("first: %d etag %q", first.StatusCode, etag)
	}
	if cc := first.Header.Get("Cache-Control"); !strings.Contains(cc, "private") {
		t.Errorf("Cache-Control %q", cc)
	}
	again := req("/api/projects/"+a.pid+"/model?version=1", etag)
	again.Body.Close()
	if again.StatusCode != http.StatusNotModified {
		t.Fatalf("repeat with If-None-Match: %d, want 304", again.StatusCode)
	}
	// a decision changes the model, so the old ETag no longer matches
	if code, b := a.do("PUT", "/api/projects/"+a.pid+"/overrides", a.token, map[string]string{"subject_type": "entity", "name": "Vendor", "action": "reject"}); code != 200 {
		t.Fatalf("override %d %s", code, b)
	}
	if r := req("/api/projects/"+a.pid+"/model?version=1", etag); r.StatusCode != 200 {
		t.Fatalf("after an override the old ETag must not give 304, got %d", r.StatusCode)
	}

	// keyset paging: three projects, two per page, no overlap, last page has a null cursor
	for _, n := range []string{"p2", "p3"} {
		a.do("POST", "/api/projects", a.token, map[string]string{"name": n})
	}
	var seen []string
	cursor := ""
	for pages := 0; pages < 5; pages++ {
		u := "/api/projects?limit=2"
		if cursor != "" {
			u += "&cursor=" + url.QueryEscape(cursor)
		}
		_, b := a.do("GET", u, a.token, nil)
		var pg struct {
			Items      []struct{ ID string }
			NextCursor *string `json:"next_cursor"`
		}
		json.Unmarshal(b, &pg)
		for _, it := range pg.Items {
			seen = append(seen, it.ID)
		}
		if pg.NextCursor == nil {
			break
		}
		cursor = *pg.NextCursor
	}
	uniq := map[string]bool{}
	for _, id := range seen {
		uniq[id] = true
	}
	if len(seen) != 3 || len(uniq) != 3 {
		t.Fatalf("paging returned %v", seen)
	}
}
