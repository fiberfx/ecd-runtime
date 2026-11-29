package lake

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// mint returns a token of n random bytes, base64url without padding, and the hex sha256 of its bytes.
func mint(t *testing.T, n int) (token, sum string) {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(b)
	return base64.RawURLEncoding.EncodeToString(b), hex.EncodeToString(s[:])
}

func table(lines ...string) string {
	return AccessHeader + "\n" + strings.Join(lines, "\n") + "\n"
}

func TestParseAccessGood(t *testing.T) {
	_, h1 := mint(t, TokenBytes)
	_, h2 := mint(t, TokenBytes)
	_, h3 := mint(t, TokenBytes)
	text := strings.ReplaceAll(table(
		"agent\t"+h1+"\tviews,sql\t-\t0",
		"",
		"script\t"+strings.ToUpper(h2)+"\tsql\t2026-12-01T00:00:00Z\t0",
		"gone\t"+h3+"\tviews\t2026-11-29T20:00:00+01:00\t1",
	), "\n", "\r\n")
	a, err := ParseAccess(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.grants) != 3 {
		t.Fatalf("grants = %d, want 3", len(a.grants))
	}
	g := a.grants[0]
	if g.name != "agent" || g.scopes != scopeViews|scopeSQL || !g.notAfter.IsZero() || g.disabled {
		t.Errorf("agent = %+v", g)
	}
	if g := a.grants[1]; g.scopes != scopeSQL || !g.notAfter.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("script = %+v", g)
	}
	if g := a.grants[2]; !g.disabled || !g.notAfter.Equal(time.Date(2026, 11, 29, 19, 0, 0, 0, time.UTC)) {
		t.Errorf("gone = %+v", g)
	}
}

func TestParseAccessMalformedNamesTheLine(t *testing.T) {
	_, h := mint(t, TokenBytes)
	_, h2 := mint(t, TokenBytes)
	ok := "agent\t" + h + "\tviews\t-\t0"
	cases := []struct{ name, text, want string }{
		{"empty", "", "line 1: no header"},
		{"blank only", "\n\n", "line 1: no header"},
		{"header only", AccessHeader + "\n", "no consumer"},
		{"wrong header", "name\ttoken\tscopes\tnot_after\tdisabled\n" + ok, "line 1: want the header"},
		{"header after blank", "\n" + "name,token_sha256\n" + ok, "line 2: want the header"},
		{"four fields", table(ok, "x\t"+h2+"\tviews\t-"), "line 3: 4 tab-separated fields"},
		{"spaces not tabs", table(ok, "x "+h2+" views - 0"), "line 3: 1 tab-separated fields"},
		{"empty name", table("\t" + h + "\tviews\t-\t0"), "line 2: name"},
		{"short hash", table("x\t" + h[:62] + "\tviews\t-\t0"), "line 2: token_sha256 is not 64 hex"},
		{"not hex", table("x\t" + strings.Repeat("g", 64) + "\tviews\t-\t0"), "line 2: token_sha256 is not 64 hex"},
		{"unknown scope", table("x\t" + h + "\tviews,files\t-\t0"), `line 2: scope "files"`},
		{"empty scopes", table("x\t" + h + "\t\t-\t0"), `line 2: scope ""`},
		{"bad not_after", table("x\t" + h + "\tviews\t2026-12-01\t0"), `line 2: not_after "2026-12-01"`},
		{"bad disabled", table("x\t" + h + "\tviews\t-\tyes"), `line 2: disabled "yes"`},
		{"repeated name", table(ok, "agent\t"+h2+"\tsql\t-\t0"), `line 3: name "agent" repeated`},
		{"repeated hash", table(ok, "other\t"+h+"\tsql\t-\t0"), "line 3: token_sha256 repeated"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, err := ParseAccess(c.text)
			if err == nil {
				t.Fatalf("parsed %d grants, want an error containing %q", len(a.grants), c.want)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %q does not contain %q", err, c.want)
			}
		})
	}
}

func TestAuthorize(t *testing.T) {
	views, hv := mint(t, TokenBytes)
	sql, hs := mint(t, TokenBytes)
	expired, he := mint(t, TokenBytes)
	disabled, hd := mint(t, TokenBytes)
	unknown, _ := mint(t, TokenBytes)
	short, hShort := mint(t, TokenBytes-1)
	long, hLong := mint(t, TokenBytes+1)
	a, err := ParseAccess(table(
		"views\t"+hv+"\tviews\t2026-11-29T21:00:00Z\t0",
		"sql\t"+hs+"\tsql\t-\t0",
		"expired\t"+he+"\tviews,sql\t2026-11-29T19:59:59Z\t0",
		"disabled\t"+hd+"\tviews,sql\t-\t1",
		// Hashes of wrong-length tokens are in the table: the length check refuses them, not the lookup.
		"short\t"+hShort+"\tviews,sql\t-\t0",
		"long\t"+hLong+"\tviews,sql\t-\t0",
	))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	raw, _ := base64.RawURLEncoding.DecodeString(views)
	cases := []struct {
		name   string
		auth   []string
		want   scope
		status int
	}{
		{"views token, views", []string{"Bearer " + views}, scopeViews, 0},
		{"scheme case-insensitive", []string{"bearer " + views}, scopeViews, 0},
		{"views token, sql", []string{"Bearer " + views}, scopeSQL, 403},
		{"sql token, sql", []string{"Bearer " + sql}, scopeSQL, 0},
		{"sql token, views", []string{"Bearer " + sql}, scopeViews, 403},
		{"no header", nil, scopeViews, 401},
		{"two headers", []string{"Bearer " + views, "Bearer " + views}, scopeViews, 401},
		{"empty", []string{""}, scopeViews, 401},
		{"no scheme", []string{views}, scopeViews, 401},
		{"basic", []string{"Basic " + views}, scopeViews, 401},
		{"unknown", []string{"Bearer " + unknown}, scopeViews, 401},
		{"31 bytes", []string{"Bearer " + short}, scopeViews, 401},
		{"33 bytes", []string{"Bearer " + long}, scopeViews, 401},
		{"padded", []string{"Bearer " + base64.URLEncoding.EncodeToString(raw)}, scopeViews, 401},
		{"std alphabet", []string{"Bearer " + strings.NewReplacer("-", "+", "_", "/").Replace(views) + "+/"}, scopeViews, 401},
		{"hex of the hash", []string{"Bearer " + hv}, scopeViews, 401},
		{"expired", []string{"Bearer " + expired}, scopeViews, 401},
		{"disabled", []string{"Bearer " + disabled}, scopeSQL, 401},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			for _, v := range c.auth {
				r.Header.Add("Authorization", v)
			}
			if got := a.authorize(r, c.want); got != c.status {
				t.Fatalf("authorize = %d, want %d", got, c.status)
			}
		})
	}

	// not_after is the last valid instant.
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer "+views)
	now = time.Date(2026, 11, 29, 21, 0, 0, 0, time.UTC)
	if got := a.authorize(r, scopeViews); got != 0 {
		t.Errorf("at not_after: %d, want 0", got)
	}
	now = now.Add(time.Nanosecond)
	if got := a.authorize(r, scopeViews); got != 401 {
		t.Errorf("after not_after: %d, want 401", got)
	}
}

// TestLookupConstantTime: the compare is crypto/subtle's, and every lookup of a well-formed token calls
// it once per grant wherever its match is, or none, so the scan's time does not depend on the table's contents.
func TestLookupConstantTime(t *testing.T) {
	if reflect.ValueOf(ctEqual).Pointer() != reflect.ValueOf(subtle.ConstantTimeCompare).Pointer() {
		t.Fatal("ctEqual is not subtle.ConstantTimeCompare")
	}
	var tokens, lines []string
	for i := 0; i < 5; i++ {
		tok, h := mint(t, TokenBytes)
		tokens = append(tokens, tok)
		lines = append(lines, string(rune('a'+i))+"\t"+h+"\tviews\t-\t0")
	}
	a, err := ParseAccess(table(lines...))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	ctEqual = func(x, y []byte) int { calls++; return subtle.ConstantTimeCompare(x, y) }
	t.Cleanup(func() { ctEqual = subtle.ConstantTimeCompare })

	unknown, _ := mint(t, TokenBytes)
	for i, tok := range append(tokens, unknown) {
		calls = 0
		g := a.lookup("Bearer " + tok)
		if i < len(tokens) && (g == nil || g.name != string(rune('a'+i))) {
			t.Errorf("token %d: grant %v", i, g)
		}
		if i == len(tokens) && g != nil {
			t.Errorf("unknown token found %q", g.name)
		}
		if calls != len(tokens) {
			t.Errorf("token %d: %d compares, want %d", i, calls, len(tokens))
		}
	}
}
