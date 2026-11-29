package lake

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"

	"github.com/duckdb/duckdb-go/v2"
)

// InstallExtensions installs DuckDB's sqlite extension into dir, the extension directory Open reads, and loads it
// once from there to prove it loads. It needs the network (extensions.duckdb.org) and runs at image build, never in
// the door: Open turns autoinstall off and only LOADs what this wrote, so the platform folder under dir is libduckdb's
// own by construction.
func InstallExtensions(dir string) error {
	v := url.Values{}
	v.Set("threads", "1")
	v.Set("extension_directory", dir)
	c, err := duckdb.NewConnector("?"+v.Encode(), nil)
	if err != nil {
		return fmt.Errorf("lake: install extensions: %w", err)
	}
	db := sql.OpenDB(c)
	defer db.Close()
	ctx := context.Background()
	for _, q := range []string{"INSTALL sqlite", "LOAD sqlite"} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("lake: install extensions: %s: %w", q, err)
		}
	}
	return nil
}
