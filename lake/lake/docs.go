package lake

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	htmltemplate "html/template"
	"sort"
	"strings"
	texttemplate "text/template"
)

// openapiJSON is the OpenAPI 3.1 document of every route under /api/v1, answered as is at GET /api/v1/openapi.json.
//
//go:embed openapi.json
var openapiJSON []byte

//go:embed api.html.tmpl
var apiHTMLTemplate string

//go:embed api.md.tmpl
var apiMDTemplate string

// apiDocs are the pages of GET /api/v1/docs and GET /api/v1/docs.md, rendered once at startup from openapiJSON, so they cannot
// drift from it. An embedded document that does not parse stops the door at startup, as template.Must does.
var apiDocs = mustRenderDocs(openapiJSON)

type docs struct{ html, md []byte }

func mustRenderDocs(b []byte) docs {
	d, err := renderDocs(b)
	if err != nil {
		panic("lake: openapi.json: " + err.Error())
	}
	return d
}

// openapiDoc is the part of an OpenAPI 3.1 document the pages show.
type openapiDoc struct {
	OpenAPI string `json:"openapi"`
	Info    struct {
		Title       string `json:"title"`
		Version     string `json:"version"`
		Summary     string `json:"summary"`
		Description string `json:"description"`
	} `json:"info"`
	Tags []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"tags"`
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components struct {
		SecuritySchemes map[string]struct {
			Scheme       string `json:"scheme"`
			BearerFormat string `json:"bearerFormat"`
			Description  string `json:"description"`
		} `json:"securitySchemes"`
		Headers map[string]docHeader       `json:"headers"`
		Schemas map[string]json.RawMessage `json:"schemas"`
	} `json:"components"`
}

type docOperation struct {
	Tags        []string              `json:"tags"`
	Summary     string                `json:"summary"`
	Description string                `json:"description"`
	Security    []map[string][]string `json:"security"`
	Parameters  []struct {
		Name        string          `json:"name"`
		In          string          `json:"in"`
		Description string          `json:"description"`
		Required    bool            `json:"required"`
		Schema      json.RawMessage `json:"schema"`
	} `json:"parameters"`
	RequestBody *struct {
		Description string              `json:"description"`
		Required    bool                `json:"required"`
		MaxBytes    int                 `json:"x-max-body-bytes"`
		Content     map[string]docMedia `json:"content"`
	} `json:"requestBody"`
	Responses map[string]struct {
		Description string               `json:"description"`
		Headers     map[string]docHeader `json:"headers"`
		Content     map[string]docMedia  `json:"content"`
	} `json:"responses"`
}

type docMedia struct {
	Schema  json.RawMessage `json:"schema"`
	Example json.RawMessage `json:"example"`
}

type docHeader struct {
	Ref         string `json:"$ref"`
	Description string `json:"description"`
}

// docMethods are the operation keys of an OpenAPI path item, in the order the pages list them.
var docMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

// docOp is one operation of the document: its method in upper case, its path and its body.
type docOp struct {
	method, path string
	op           docOperation
}

// parseOpenAPI reads an OpenAPI document; an operation that does not decode is an error that names it.
func parseOpenAPI(b []byte) (*openapiDoc, []docOp, error) {
	var doc openapiDoc
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, nil, err
	}
	var ops []docOp
	for path, item := range doc.Paths {
		for _, m := range docMethods {
			raw, ok := item[m]
			if !ok {
				continue
			}
			var op docOperation
			if err := json.Unmarshal(raw, &op); err != nil {
				return nil, nil, fmt.Errorf("%s %s: %w", strings.ToUpper(m), path, err)
			}
			ops = append(ops, docOp{strings.ToUpper(m), path, op})
		}
	}
	sort.Slice(ops, func(i, j int) bool {
		if ops[i].path != ops[j].path {
			return ops[i].path < ops[j].path
		}
		return methodRank(ops[i].method) < methodRank(ops[j].method)
	})
	return &doc, ops, nil
}

func methodRank(m string) int {
	for i, v := range docMethods {
		if strings.EqualFold(v, m) {
			return i
		}
	}
	return len(docMethods)
}

// page is what both templates read.
type page struct {
	Title, Version, OpenAPI, Summary, Description string
	Groups                                        []pageGroup
	Security                                      []pageNote
	Schemas                                       []pageNote
}

type pageGroup struct {
	Name, Description string
	Ops               []pageOp
}

type pageOp struct {
	Method, Path, Anchor, Summary, Description, Scope string
	Params                                            []pageParam
	Body                                              *pageBody
	Responses                                         []pageResponse
}

type pageParam struct {
	Name, In, Description, Schema string
	Required                      bool
}

type pageBody struct {
	Description string
	Required    bool
	MaxBytes    int
	Media       []pageMedia
}

type pageResponse struct {
	Status, Description string
	Headers             []pageNote
	Media               []pageMedia
}

// pageMedia is one content type: Schema is a component's name when Ref, else the schema as compact JSON.
type pageMedia struct {
	Type, Schema, Example string
	Ref                   bool
}

type pageNote struct{ Name, Text string }

func renderDocs(b []byte) (docs, error) {
	p, err := buildPage(b)
	if err != nil {
		return docs{}, err
	}
	funcs := map[string]any{"cell": mdCell}
	ht, err := htmltemplate.New("api.html").Parse(apiHTMLTemplate)
	if err != nil {
		return docs{}, err
	}
	mt, err := texttemplate.New("api.md").Funcs(funcs).Parse(apiMDTemplate)
	if err != nil {
		return docs{}, err
	}
	var h, m bytes.Buffer
	if err := ht.Execute(&h, p); err != nil {
		return docs{}, err
	}
	if err := mt.Execute(&m, p); err != nil {
		return docs{}, err
	}
	return docs{html: h.Bytes(), md: m.Bytes()}, nil
}

func buildPage(b []byte) (*page, error) {
	doc, ops, err := parseOpenAPI(b)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.1.") {
		return nil, fmt.Errorf("openapi %q, want 3.1.x", doc.OpenAPI)
	}
	p := &page{Title: doc.Info.Title, Version: doc.Info.Version, OpenAPI: doc.OpenAPI,
		Summary: doc.Info.Summary, Description: doc.Info.Description}

	group := map[string]int{}
	for _, t := range doc.Tags {
		group[t.Name] = len(p.Groups)
		p.Groups = append(p.Groups, pageGroup{Name: t.Name, Description: t.Description})
	}
	for _, o := range ops {
		po, err := buildOp(doc, o)
		if err != nil {
			return nil, err
		}
		tag := "other"
		if len(o.op.Tags) > 0 {
			tag = o.op.Tags[0]
		}
		i, ok := group[tag]
		if !ok {
			i = len(p.Groups)
			group[tag] = i
			p.Groups = append(p.Groups, pageGroup{Name: tag})
		}
		p.Groups[i].Ops = append(p.Groups[i].Ops, po)
	}

	for _, name := range sortedKeys(doc.Components.SecuritySchemes) {
		s := doc.Components.SecuritySchemes[name]
		p.Security = append(p.Security, pageNote{name, strings.TrimSpace(fmt.Sprintf("%s (%s). %s", s.Scheme, s.BearerFormat, s.Description))})
	}
	for _, name := range sortedKeys(doc.Components.Schemas) {
		var out bytes.Buffer
		if err := json.Indent(&out, doc.Components.Schemas[name], "", "  "); err != nil {
			return nil, fmt.Errorf("schema %s: %w", name, err)
		}
		p.Schemas = append(p.Schemas, pageNote{name, out.String()})
	}
	return p, nil
}

func buildOp(doc *openapiDoc, o docOp) (pageOp, error) {
	po := pageOp{Method: o.method, Path: o.path, Anchor: anchor(o.method + " " + o.path),
		Summary: o.op.Summary, Description: o.op.Description, Scope: "none: no token"}
	var scopes []string
	for _, req := range o.op.Security {
		for _, name := range sortedKeys(req) {
			scopes = append(scopes, fmt.Sprintf("%s token with scope %s", name, strings.Join(req[name], ", ")))
		}
	}
	if len(scopes) > 0 {
		po.Scope = strings.Join(scopes, "; or ")
	}
	for _, prm := range o.op.Parameters {
		po.Params = append(po.Params, pageParam{Name: prm.Name, In: prm.In, Description: prm.Description,
			Schema: compact(prm.Schema), Required: prm.Required})
	}
	if rb := o.op.RequestBody; rb != nil {
		media, err := buildMedia(rb.Content)
		if err != nil {
			return pageOp{}, fmt.Errorf("%s %s: request body: %w", o.method, o.path, err)
		}
		po.Body = &pageBody{Description: rb.Description, Required: rb.Required, MaxBytes: rb.MaxBytes, Media: media}
	}
	if len(o.op.Responses) == 0 {
		return pageOp{}, fmt.Errorf("%s %s: no responses", o.method, o.path)
	}
	for _, status := range sortedKeys(o.op.Responses) {
		r := o.op.Responses[status]
		media, err := buildMedia(r.Content)
		if err != nil {
			return pageOp{}, fmt.Errorf("%s %s: %s: %w", o.method, o.path, status, err)
		}
		pr := pageResponse{Status: status, Description: r.Description, Media: media}
		for _, name := range sortedKeys(r.Headers) {
			h := r.Headers[name]
			if ref, ok := strings.CutPrefix(h.Ref, "#/components/headers/"); ok {
				c, found := doc.Components.Headers[ref]
				if !found {
					return pageOp{}, fmt.Errorf("%s %s: %s: header %s: no component %s", o.method, o.path, status, name, ref)
				}
				h = c
			}
			pr.Headers = append(pr.Headers, pageNote{name, h.Description})
		}
		po.Responses = append(po.Responses, pr)
	}
	return po, nil
}

func buildMedia(content map[string]docMedia) ([]pageMedia, error) {
	var out []pageMedia
	for _, typ := range sortedKeys(content) {
		c := content[typ]
		m := pageMedia{Type: typ, Schema: compact(c.Schema), Example: compact(c.Example)}
		var ref struct {
			Ref string `json:"$ref"`
		}
		if json.Unmarshal(c.Schema, &ref) == nil && ref.Ref != "" {
			name, ok := strings.CutPrefix(ref.Ref, "#/components/schemas/")
			if !ok {
				return nil, fmt.Errorf("%s: $ref %s is not a component schema", typ, ref.Ref)
			}
			m.Schema, m.Ref = name, true
		}
		out = append(out, m)
	}
	return out, nil
}

func compact(raw json.RawMessage) string {
	var b bytes.Buffer
	if len(raw) == 0 || json.Compact(&b, raw) != nil {
		return ""
	}
	return b.String()
}

// anchor turns "POST /api/v1/sql" into "post-api-v1-sql".
func anchor(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// mdCell keeps a value inside one Markdown table cell.
func mdCell(s string) string {
	return strings.NewReplacer("|", `\|`, "\n", " ").Replace(s)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
