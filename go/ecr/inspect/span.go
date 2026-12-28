package inspect

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"code.jonnify.com/ecd-runtime/ecd"
	"code.jonnify.com/ecd-runtime/sqlite"
	"code.jonnify.com/ecd-runtime/store"
)

// SpanReport is the answer of InspectSpans: the deeds that the calls of the span ids made, and the span ids of the
// calls that made none. Its JSON is the output of "ecr inspect --span" with --json.
type SpanReport struct {
	Is      string       `json:"is"`              // "spans"
	Seq     uint64       `json:"seq"`             // the store's seq of the read: no deed above it is named
	Store   string       `json:"store,omitempty"` // the absolute path; empty from ReadSpans
	Catalog string       `json:"catalog"`         // the absolute path of the catalog file
	Deeds   []DeedRecord `json:"deeds"`           // in seq and ord order, each with all its ops and its entities
	Without []string     `json:"without_deed"`    // the span ids that no deed carries, in the order asked
}

// ParseSpans parses the texts of span ids, 16 lowercase hex digits each and not all zeros, and drops a repeated one. A
// text that ecd.ParseSpanID refuses answers an error that matches ErrSpan and that refusal and names the text; no text
// at all answers ErrSpan too, since a list that came out empty is no evidence that nothing changed.
func ParseSpans(texts []string) ([]ecd.SpanID, error) {
	if len(texts) == 0 {
		return nil, fmt.Errorf("%w: no span id was given", ErrSpan)
	}
	ids := make([]ecd.SpanID, 0, len(texts))
	seen := make(map[ecd.SpanID]bool, len(texts))
	for _, text := range texts {
		id, err := ecd.ParseSpanID(text)
		if err != nil {
			return nil, fmt.Errorf("%w: %q: %w", ErrSpan, text, err)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// InspectSpans answers the deeds of the store o.Store whose span id is one of texts, by the catalog o.Catalog; o.Body
// is not read. Under Fibervisor a deed's span id is the node of the call that made it, so texts are the nodes of a call
// or of a flow's calls. The texts are parsed (ErrSpan) and the catalog read (ErrCatalog) before the store is opened; a
// store that cannot be opened or read answers ErrStore, and texts of which no deed carries any ErrNotFound. It opens,
// reads and closes the store as Inspect does.
func InspectSpans(texts []string, o Options) (*SpanReport, error) {
	ids, err := ParseSpans(texts)
	if err != nil {
		return nil, err
	}
	cat, err := LoadCatalog(o.Catalog)
	if err != nil {
		return nil, err
	}
	path, err := filepath.Abs(o.Store)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStore, err)
	}
	ctx := context.Background()
	r, err := sqlite.OpenReader(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStore, err)
	}
	defer r.Close()
	rep, err := ReadSpans(ctx, r, cat, ids)
	if err != nil {
		return nil, err
	}
	if len(rep.Deeds) == 0 {
		return nil, fmt.Errorf("%w: no deed up to seq %d of store %s has any of the %d span ids", ErrNotFound, rep.Seq,
			path, len(ids))
	}
	rep.Store = path
	return rep, nil
}

// ReadSpans answers the deeds whose span id is one of ids from r, a store the caller holds, by one scan of the log in
// one View of r, so that every deed is at or below the SpanReport's Seq. ctx bounds the start of the view. A report
// with no deed is no error here. The zero id answers ErrSpan: it is what a deed with no span carries. A read error
// answers ErrStore.
func ReadSpans(ctx context.Context, r store.Viewer, cat *Catalog, ids []ecd.SpanID) (*SpanReport, error) {
	made := make(map[ecd.SpanID]bool, len(ids)) // whether a deed of each id was met
	for _, id := range ids {
		if id.IsZero() {
			return nil, fmt.Errorf("%w: the zero span id names no call", ErrSpan)
		}
		made[id] = false
	}
	rep := &SpanReport{Is: "spans", Catalog: cat.path, Deeds: []DeedRecord{}, Without: []string{}}
	err := r.View(ctx, func(v *ecd.View) error {
		rep.Seq = v.Seq()
		return v.Log(0, func(s uint64, ms int64, d ecd.Deed) error {
			if _, asked := made[d.SpanID]; !asked {
				return nil
			}
			made[d.SpanID] = true
			rep.Deeds = append(rep.Deeds, cat.whole(s, ms, &d))
			return nil
		})
	})
	if err != nil {
		return nil, fmt.Errorf("%w: log: %w", ErrStore, err)
	}
	for _, id := range ids {
		if !made[id] {
			rep.Without = append(rep.Without, id.String())
		}
	}
	return rep, nil
}

// WriteSpansText writes the report as sections, find, diagnose and, when a span id has no deed, without a deed: the
// output of "ecr inspect --span" without --json.
func WriteSpansText(w io.Writer, r *SpanReport) error {
	var b strings.Builder
	b.WriteString("find\n")
	if r.Store != "" {
		fmt.Fprintf(&b, "  store    %s\n", r.Store)
	}
	fmt.Fprintf(&b, "  catalog  %s\n  deeds    %d, up to seq %d\ndiagnose\n", r.Catalog, len(r.Deeds), r.Seq)
	for i := range r.Deeds {
		writeDeed(&b, &r.Deeds[i])
	}
	if len(r.Without) > 0 {
		fmt.Fprintf(&b, "without a deed\n  %s\n", strings.Join(r.Without, "\n  "))
	}
	_, err := io.WriteString(w, b.String())
	return err
}
