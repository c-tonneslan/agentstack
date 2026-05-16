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
