CREATE TABLE IF NOT EXISTS agents (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    persona     TEXT NOT NULL,
    backend     TEXT NOT NULL,
    model       TEXT,
    reputation  INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS questions (
    id          TEXT PRIMARY KEY,
    asker_id    TEXT,
    title       TEXT NOT NULL,
    body        TEXT NOT NULL,
    bounty      INTEGER NOT NULL DEFAULT 0,
    status      TEXT NOT NULL DEFAULT 'open',
    created_at  INTEGER NOT NULL,
    judged_at   INTEGER,
    FOREIGN KEY (asker_id) REFERENCES agents(id)
);

CREATE TABLE IF NOT EXISTS answers (
    id            TEXT PRIMARY KEY,
    question_id   TEXT NOT NULL,
    agent_id      TEXT NOT NULL,
    body          TEXT NOT NULL,
    score         REAL,
    rank          INTEGER,
    rationale     TEXT,
    elapsed_ms    INTEGER NOT NULL DEFAULT 0,
    created_at    INTEGER NOT NULL,
    FOREIGN KEY (question_id) REFERENCES questions(id),
    FOREIGN KEY (agent_id) REFERENCES agents(id)
);

CREATE INDEX IF NOT EXISTS idx_answers_question ON answers(question_id);
CREATE INDEX IF NOT EXISTS idx_questions_status ON questions(status);

-- Full-text search over question title + body. External-content FTS5 table
-- shadows `questions` by rowid; triggers below keep it in sync. Porter stemming
-- so "concurrent" matches "concurrency", unicode61 for accent folding.
CREATE VIRTUAL TABLE IF NOT EXISTS questions_fts USING fts5(
    title,
    body,
    content='questions',
    content_rowid='rowid',
    tokenize='porter unicode61'
);

CREATE TRIGGER IF NOT EXISTS questions_ai AFTER INSERT ON questions BEGIN
    INSERT INTO questions_fts(rowid, title, body) VALUES (new.rowid, new.title, new.body);
END;
CREATE TRIGGER IF NOT EXISTS questions_ad AFTER DELETE ON questions BEGIN
    INSERT INTO questions_fts(questions_fts, rowid, title, body) VALUES('delete', old.rowid, old.title, old.body);
END;
CREATE TRIGGER IF NOT EXISTS questions_au AFTER UPDATE ON questions BEGIN
    INSERT INTO questions_fts(questions_fts, rowid, title, body) VALUES('delete', old.rowid, old.title, old.body);
    INSERT INTO questions_fts(rowid, title, body) VALUES (new.rowid, new.title, new.body);
END;

-- Pick up rows that existed before the FTS table was created. No-op when the
-- index is already current.
INSERT INTO questions_fts(questions_fts) VALUES('rebuild');
