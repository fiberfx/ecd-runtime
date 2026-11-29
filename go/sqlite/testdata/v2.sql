-- A store of user_version 2 as sqlite.Create made it before schema version 3: its four tables and their index,
-- exactly as they were, and the deeds of two seqs. The test sets journal_mode WAL before it runs this file.
--
-- Seq 1, at 1795296329728: deed D0 (ord 0) spawns E0 and sets its component 1 to 1; deed D1 (ord 1, trace
-- 4bf92f3577b34da6a3ce929d0e0e4736, span 00f067aa0ba902b7) spawns E1 and sets its component 1 to 2.
-- Seq 2, at 1795296330728: deed D2 (ord 0) sets the tag 3 of E0 and destroys E1.
-- E0 and E1 are eids of system tst, kind aaa, time 1795296329728, writer 1, counts 0 and 1; D0, D1 and D2 are of kind
-- ded with counts 0, 1 and 2.
CREATE TABLE entity (
  id   BLOB    NOT NULL PRIMARY KEY CHECK (length(id) = 16),
  seq  INTEGER NOT NULL,
  gone INTEGER
) STRICT, WITHOUT ROWID;
CREATE TABLE state (
  id    BLOB    NOT NULL REFERENCES entity (id) CHECK (length(id) = 16),
  cid   INTEGER NOT NULL,
  value BLOB,
  seq   INTEGER NOT NULL,
  PRIMARY KEY (id, cid)
) STRICT, WITHOUT ROWID;
CREATE TABLE deed (
  id       BLOB    NOT NULL PRIMARY KEY CHECK (length(id) = 16),
  seq      INTEGER NOT NULL,
  ord      INTEGER NOT NULL,
  at       INTEGER NOT NULL,
  trace_id BLOB    CHECK (trace_id IS NULL OR length(trace_id) = 16),
  span_id  BLOB    CHECK (span_id IS NULL OR length(span_id) = 8)
) STRICT, WITHOUT ROWID;
CREATE UNIQUE INDEX deed_order ON deed (seq, ord);
CREATE TABLE deed_body (
  id   BLOB NOT NULL UNIQUE CHECK (length(id) = 16),
  body BLOB NOT NULL
) STRICT;
INSERT INTO entity (id, seq, gone) VALUES
  (x'ce32631801a200000000000000040000', 2, NULL),
  (x'ce32631801a200000000000000040001', 2, 2);
INSERT INTO state (id, cid, value, seq) VALUES
  (x'ce32631801a200000000000000040000', 1, x'0000000000000001', 1),
  (x'ce32631801a200000000000000040000', 3, NULL, 2);
INSERT INTO deed (id, seq, ord, at, trace_id, span_id) VALUES
  (x'ce32952401a200000000000000040000', 1, 0, 1795296329728, NULL, NULL),
  (x'ce32952401a200000000000000040001', 1, 1, 1795296329728, x'4bf92f3577b34da6a3ce929d0e0e4736', x'00f067aa0ba902b7'),
  (x'ce32952401a200000000000000040002', 2, 0, 1795296330728, NULL, NULL);
INSERT INTO deed_body (id, body) VALUES
  (x'ce32952401a200000000000000040000', x'01ce32631801a20000000000000004000000000000000002ce32631801a2000000000000000400000001000000080000000000000001'),
  (x'ce32952401a200000000000000040001', x'01ce32631801a20000000000000004000100000000000002ce32631801a2000000000000000400010001000000080000000000000002'),
  (x'ce32952401a200000000000000040002', x'02ce32631801a20000000000000004000000030000000004ce32631801a200000000000000040001000000000000');
PRAGMA user_version = 2;
