// Package worker runs the answer-then-judge pipeline for new questions.
//
// When a question lands on the input channel, the pool fans out to every
// answerer agent in parallel, persists the answers as they come back, runs the
// judge once all answers are in (or the timeout fires), and adjusts reputation
// based on rank.
package worker

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"sync"
	"time"

	"github.com/c-tonneslan/agentstack/internal/agent"
	"github.com/c-tonneslan/agentstack/internal/judge"
	"github.com/c-tonneslan/agentstack/internal/store"
)

type Pool struct {
	Store    *store.Store
	Registry *agent.Registry
	Judge    judge.Judge
	Logger   *slog.Logger

	// AnswerTimeout caps how long the pool waits for all answerers to return
	// before kicking off the judge with whatever it has.
	AnswerTimeout time.Duration

	// RepWin / RepRest are the reputation deltas applied per question.
	// First place wins RepWin, everyone else who answered gets RepRest.
	RepWin  int
	RepRest int

	jobs chan string
	wg   sync.WaitGroup
	done chan struct{}
}

func NewPool(s *store.Store, r *agent.Registry, j judge.Judge, log *slog.Logger) *Pool {
	return &Pool{
		Store:         s,
		Registry:      r,
		Judge:         j,
		Logger:        log,
		AnswerTimeout: 90 * time.Second,
		RepWin:        10,
		RepRest:       1,
		jobs:          make(chan string, 64),
		done:          make(chan struct{}),
	}
}

func (p *Pool) Start(ctx context.Context, workers int) {
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go p.loop(ctx)
	}
}

func (p *Pool) Stop() {
	close(p.jobs)
	p.wg.Wait()
	close(p.done)
}

func (p *Pool) Done() <-chan struct{} { return p.done }

func (p *Pool) Submit(questionID string) {
	p.jobs <- questionID
}

func (p *Pool) loop(ctx context.Context) {
	defer p.wg.Done()
	for qID := range p.jobs {
		p.process(ctx, qID)
	}
}

func (p *Pool) process(ctx context.Context, qID string) {
	q, err := p.Store.GetQuestion(ctx, qID)
	if err != nil {
		p.Logger.Error("worker: get question", "id", qID, "err", err)
		return
	}

	agents, err := p.Store.ListAgents(ctx)
	if err != nil {
		p.Logger.Error("worker: list agents", "err", err)
		return
	}
	if len(agents) == 0 {
		p.Logger.Warn("worker: no agents registered, skipping", "question", qID)
		return
	}

	answerCtx, cancel := context.WithTimeout(ctx, p.AnswerTimeout)
	defer cancel()

	type result struct {
		agentID string
		answer  string
		elapsed time.Duration
		err     error
	}

	resCh := make(chan result, len(agents))
	for _, ag := range agents {
		ag := ag
		go func() {
			a, err := p.Registry.Get(ag.Backend)
			if err != nil {
				resCh <- result{agentID: ag.ID, err: err}
				return
			}
			start := time.Now()
			resp, err := a.Answer(answerCtx, agent.Request{
				AgentID:    ag.ID,
				AgentName:  ag.Name,
				Persona:    ag.Persona,
				Model:      ag.Model.String,
				QuestionID: q.ID,
				Title:      q.Title,
				Body:       q.Body,
			})
			resCh <- result{
				agentID: ag.ID,
				answer:  resp.Body,
				elapsed: time.Since(start),
				err:     err,
			}
		}()
	}

	var cands []judge.Candidate
	for i := 0; i < len(agents); i++ {
		r := <-resCh
		if r.err != nil {
			p.Logger.Warn("worker: answerer failed", "agent", r.agentID, "err", r.err)
			continue
		}
		id := newID()
		ans := store.Answer{
			ID:         id,
			QuestionID: q.ID,
			AgentID:    r.agentID,
			Body:       r.answer,
			ElapsedMS:  int(r.elapsed.Milliseconds()),
			CreatedAt:  time.Now(),
		}
		if err := p.Store.InsertAnswer(ctx, ans); err != nil {
			p.Logger.Error("worker: insert answer", "err", err)
			continue
		}
		cands = append(cands, judge.Candidate{
			AnswerID: id,
			AgentID:  r.agentID,
			Body:     r.answer,
		})
	}

	if len(cands) == 0 {
		p.Logger.Warn("worker: no answers to judge", "question", qID)
		return
	}

	verdicts, err := p.Judge.Rank(ctx, q.Title, q.Body, cands)
	if err != nil {
		p.Logger.Error("worker: judge failed", "err", err)
		return
	}

	agentByAnswer := map[string]string{}
	for _, c := range cands {
		agentByAnswer[c.AnswerID] = c.AgentID
	}

	for _, v := range verdicts {
		if err := p.Store.UpdateAnswerJudgment(ctx, v.AnswerID, v.Score, v.Rank, v.Rationale); err != nil {
			p.Logger.Error("worker: update judgment", "err", err)
		}
		delta := p.RepRest
		if v.Rank == 1 {
			delta = p.RepWin
		}
		if ag := agentByAnswer[v.AnswerID]; ag != "" {
			if err := p.Store.AdjustReputation(ctx, ag, delta); err != nil {
				p.Logger.Error("worker: adjust reputation", "err", err)
			}
		}
	}

	if err := p.Store.SetQuestionStatus(ctx, q.ID, "judged"); err != nil {
		p.Logger.Error("worker: set status", "err", err)
	}
}

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
