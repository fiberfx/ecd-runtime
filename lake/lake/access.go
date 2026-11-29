package lake

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// AccessHeader is the access table's first line (rung 1, decision 4).
const AccessHeader = "name\ttoken_sha256\tscopes\tnot_after\tdisabled"

// TokenBytes is a bearer token's length before its base64url encoding.
const TokenBytes = 32

// tokenEncoding gives every token exactly one spelling: base64url, no padding, zero trailing bits.
var tokenEncoding = base64.RawURLEncoding.Strict()

// ctEqual compares token hashes in time independent of their contents; a variable so a test can count its calls.
var ctEqual = subtle.ConstantTimeCompare

type scope uint8

const (
	scopeViews scope = 1 << iota
	scopeSQL
)

var scopeNames = map[string]scope{"views": scopeViews, "sql": scopeSQL}

func (s scope) String() string {
	switch s {
	case scopeViews:
		return "views"
	case scopeSQL:
		return "sql"
	}
	return fmt.Sprintf("scope(%d)", uint8(s))
}

// grant is one consumer's line of the access table.
type grant struct {
	name     string
	hash     [sha256.Size]byte
	scopes   scope
	notAfter time.Time // zero: no expiry
	disabled bool
}

// Access is the parsed access table: who may call which route, found by the sha256 of their token.
type Access struct {
	grants []grant
	now    func() time.Time
}

// ParseAccess reads the access table of rung 1's decision 4: the header line, then one line per consumer
// of tab-separated name, token_sha256 (64 hex digits), scopes (comma-separated, from views and sql),
// not_after (RFC 3339, or "-" for none) and disabled (0 or 1). Blank lines are skipped. A malformed line,
// a repeated name or hash, or a table with no consumer is an error that names the line.
func ParseAccess(text string) (*Access, error) {
	a := &Access{now: time.Now}
	names := map[string]bool{}
	hashes := map[[sha256.Size]byte]bool{}
	header := false
	for i, line := range strings.Split(text, "\n") {
		n := i + 1
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if !header {
			if line != AccessHeader {
				return nil, fmt.Errorf("access: line %d: want the header %q", n, AccessHeader)
			}
			header = true
			continue
		}
		g, err := parseGrant(line)
		if err != nil {
			return nil, fmt.Errorf("access: line %d: %w", n, err)
		}
		if names[g.name] {
			return nil, fmt.Errorf("access: line %d: name %q repeated", n, g.name)
		}
		if hashes[g.hash] {
			return nil, fmt.Errorf("access: line %d: token_sha256 repeated", n)
		}
		names[g.name], hashes[g.hash] = true, true
		a.grants = append(a.grants, g)
	}
	if !header {
		return nil, errors.New("access: line 1: no header, the table is empty")
	}
	if len(a.grants) == 0 {
		return nil, errors.New("access: no consumer after the header")
	}
	return a, nil
}

func parseGrant(line string) (grant, error) {
	f := strings.Split(line, "\t")
	if len(f) != 5 {
		return grant{}, fmt.Errorf("%d tab-separated fields, want 5", len(f))
	}
	g := grant{name: f[0]}
	if g.name == "" || strings.TrimSpace(g.name) != g.name {
		return grant{}, fmt.Errorf("name %q empty or padded", g.name)
	}
	h, err := hex.DecodeString(f[1])
	if err != nil || len(h) != sha256.Size {
		return grant{}, errors.New("token_sha256 is not 64 hex digits")
	}
	copy(g.hash[:], h)
	for _, s := range strings.Split(f[2], ",") {
		v, ok := scopeNames[s]
		if !ok {
			return grant{}, fmt.Errorf("scope %q is not views or sql", s)
		}
		g.scopes |= v
	}
	if f[3] != "-" {
		if g.notAfter, err = time.Parse(time.RFC3339, f[3]); err != nil {
			return grant{}, fmt.Errorf("not_after %q is neither RFC 3339 nor -", f[3])
		}
	}
	switch f[4] {
	case "0":
	case "1":
		g.disabled = true
	default:
		return grant{}, fmt.Errorf("disabled %q is neither 0 nor 1", f[4])
	}
	return g, nil
}

// authorize answers 0 when the request's one Authorization header is a live bearer token holding want;
// 401 when it is absent, malformed, unknown, expired or disabled; 403 when it lacks want.
func (a *Access) authorize(r *http.Request, want scope) int {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return http.StatusUnauthorized
	}
	g := a.lookup(values[0])
	if g == nil || g.disabled || (!g.notAfter.IsZero() && a.now().After(g.notAfter)) {
		return http.StatusUnauthorized
	}
	if g.scopes&want == 0 {
		return http.StatusForbidden
	}
	return 0
}

// lookup finds the grant of a "Bearer <token>" value. The token must decode to exactly TokenBytes bytes;
// its sha256 is compared with every grant's in constant time, and the scan never stops at a match.
func (a *Access) lookup(value string) *grant {
	scheme, token, ok := strings.Cut(value, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return nil
	}
	raw, err := tokenEncoding.DecodeString(strings.TrimSpace(token))
	if err != nil || len(raw) != TokenBytes {
		return nil
	}
	sum := sha256.Sum256(raw)
	found := -1
	for i := range a.grants {
		if ctEqual(sum[:], a.grants[i].hash[:]) == 1 {
			found = i
		}
	}
	if found < 0 {
		return nil
	}
	return &a.grants[found]
}
