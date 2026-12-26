"""Seed and verify a disposable broker history from before the Stats indexes."""

import sqlite3
import sys
from contextlib import closing
from pathlib import Path


ROWS = 200_000
AGENT = "sandbox-smoke-upgrade-fixture"
INDEXES = ("messages_ts", "receipts_adapter")
SEQUENCE = """
WITH RECURSIVE sequence(i) AS (
    VALUES(1) UNION ALL SELECT i + 1 FROM sequence WHERE i < :rows
)
"""
STAMP = "printf('2000-01-01T00:00:00.%09dZ', :rows - i)"


def seed(source, fixture):
    if fixture.exists():
        raise ValueError(f"History fixture already exists: {fixture}")
    with closing(sqlite3.connect(source.as_uri() + "?mode=ro", uri=True)) as live:
        with closing(sqlite3.connect(fixture)) as db, db:
            live.backup(db)
            for index in INDEXES:
                db.execute(f"DROP INDEX {index}")
            # Use ordinary timestamps and enough rows that both index sorts
            # spill outside SQLite's default page cache.
            params = {"rows": ROWS, "agent": AGENT}
            db.execute(SEQUENCE + f"""
                INSERT INTO messages (seq, ts, sender, recipient, payload)
                SELECT base.seq + i, {STAMP}, :agent, '*', '{{}}'
                FROM sequence CROSS JOIN (SELECT coalesce(max(seq), 0) AS seq FROM messages) AS base
            """, params)
            db.execute(SEQUENCE + f"""
                INSERT INTO message_receipts (message_id, agent_id, session_id, adapter_received_at)
                SELECT printf('sandbox-smoke-upgrade-%d', i), :agent, :agent, {STAMP}
                FROM sequence
            """, params)


def check(fixture):
    with closing(sqlite3.connect(fixture.as_uri() + "?mode=ro", uri=True)) as db:
        indexes = {name for name, in db.execute("SELECT name FROM sqlite_schema WHERE type = 'index'")}
        if missing := set(INDEXES) - indexes:
            raise ValueError(f"Broker did not build Stats indexes: {sorted(missing)}")
        for table, field in (("messages", "sender"), ("message_receipts", "agent_id")):
            count, = db.execute(f"SELECT count(*) FROM {table} WHERE {field} = ?", (AGENT,)).fetchone()
            if count != ROWS:
                raise ValueError(f"Broker migration kept {count} of {ROWS} fixture rows in {table}")


if __name__ == "__main__":
    operation, *paths = sys.argv[1:]
    {"seed": seed, "check": check}[operation](*(Path(path) for path in paths))
