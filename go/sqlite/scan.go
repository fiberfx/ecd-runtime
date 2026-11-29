package sqlite

import (
	"fmt"

	eid "github.com/fiberfx/ecd-id/go"
	"github.com/fiberfx/ecd-runtime/go/ecd"
)

// sqlScan reads the values of one component in an eid range, above a given eid, in eid order. ?1 is the cid, ?2 and
// ?3 the kind's range and ?4 the eid after which the scan starts.
const sqlScan = `SELECT id, cid, value FROM state WHERE cid = ?1 AND id >= ?2 AND id < ?3 AND id > ?4 ORDER BY id`

// Scan calls f once with a RowSource of the stored values of component c of the entities of kind k whose eid is
// above after, in eid order: one row for each entity that holds c. The View hands it the zero after, which starts at
// the first eid of k, or an after of kind k. A destroy deletes every value of its entity, so a destroyed entity yields
// no row. Scan reads no catalog: a kind or component of which the store holds no value yields no row and answers nil.
// The source is valid only until f returns; a read of the view from f reads the same transaction. An error of f is
// returned unchanged.
func (s *snapshot) Scan(k ecd.Kind, c ecd.CID, after eid.ID, f func(src ecd.RowSource) error) error {
	r := ecd.KindRange(k)
	rows, err := s.tx.Query(sqlScan, int64(c), r.Lo[:], r.Hi[:], after[:])
	if err != nil {
		return fmt.Errorf("sqlite: scan: %w", medium(err))
	}
	defer rows.Close()
	return f(rowSource{rows})
}
