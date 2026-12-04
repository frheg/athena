package engine

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/frheg/athena/internal/llm"
	"github.com/frheg/athena/internal/store"
)

// Compaction: when a conversation nears its model's context limit, the model summarizes it, and the summary stands
// in for the messages before the cut (store.Session.Summary, SummaryBefore). The messages stay in the database and in
// the UI; only the model stops getting them.

const compactPrompt = `Summarize this conversation so far, the summary of its earlier part included if there is one, so that you can go on from the summary alone: the messages themselves will be gone. Keep what matters for going on: what the user wants and asked for, facts, numbers and names found (also from tools, files and web pages, and say which), decisions and preferences, what was done, and what is still open or promised. Leave out greetings and repetition. Write compact notes in the language of the conversation. Do not call tools; write only the summary.`

// contextLimit is the context model gets, 0 when unknown.
func (e *Engine) contextLimit(ctx context.Context, model string) int {
	if e.ContextLimit == nil {
		return 0
	}
	return e.ContextLimit(ctx, model)
}

// contextFull reports whether the model server refused a prompt as longer than its context (llama.cpp:
// exceed_context_size_error; OpenAI-style servers: context_length_exceeded).
func contextFull(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "exceed_context_size") || strings.Contains(s, "context_length_exceeded") ||
		strings.Contains(s, "exceeds the available context size")
}

// summaryTokens is how long a summary may be: a tenth of the context, between 1k and 8k tokens.
func summaryTokens(limit int) int {
	if limit <= 0 {
		return 4096
	}
	return min(8192, max(1024, limit/10))
}

// compact summarizes a conversation's messages since its last compaction, up to the message id keepFrom (0: all of
// them), with client's model. turnID is the turn it happens in ("" for one by hand).
func (e *Engine) compact(ctx context.Context, owner, principal string, sess store.Session, turnID string, client *llm.Client, keepFrom int64, vision bool, trigger, focus string) error {
	hist, _, err := e.history(ctx, owner, sess.ID, sess.SummaryBefore, keepFrom, vision)
	if err != nil {
		return err
	}
	if len(hist) == 0 {
		return ErrNothingToCompact
	}
	before := keepFrom
	if before == 0 {
		last, err := e.Store.MessagesBetween(ctx, sess.ID, sess.SummaryBefore, 0, 1)
		if err != nil {
			return err
		}
		if len(last) == 0 {
			return ErrNothingToCompact
		}
		before = last[0].ID + 1
	}
	c := client.WithReasoning("none") // a summary needs no thinking: the least the model takes
	c.MaxTokens = summaryTokens(e.contextLimit(ctx, c.Primary.Model))
	now := time.Now().In(e.Zone)
	msgs := append([]llm.Message{{Role: "system", Content: e.systemPrompt(sess, now)}}, hist...)
	instruction := compactPrompt
	if focus = strings.TrimSpace(focus); focus != "" {
		instruction += "\n\nThe user asks the summary to keep in particular: " + focus
	}
	msgs = append(msgs, llm.Message{Role: "user", Content: instruction})
	res, err := c.Chat(ctx, msgs, nil, llm.Events{})
	if err != nil {
		return err
	}
	summary := strings.TrimSpace(res.Content)
	if summary == "" {
		return errors.New("the model wrote an empty summary")
	}
	if res.Finish == "length" {
		summary += "\n(This summary was cut off at its length limit.)"
	}
	// until the next model call measures it: the system prompt with the summary in it
	next := sess
	next.Summary = summary
	tokens := len(e.systemPrompt(next, now)) / 4
	if err := e.Store.SetSummary(ctx, sess.ID, summary, before, tokens); err != nil {
		return err
	}
	e.audit(ctx, owner, principal, sess.ID, turnID, "session.compact", "", map[string]any{"trigger": trigger, "model": res.Model,
		"context_before": sess.ContextTokens, "tokens_in": res.TokensIn, "summary_tokens": res.TokensOut, "focus": focus})
	return nil
}

// compactInTurn compacts what came before the turn's own message, and reports whether it did. A failure is logged
// and the turn goes on without it.
func (e *Engine) compactInTurn(ctx context.Context, owner, principal string, sess store.Session, turnID string, client *llm.Client, keepFrom int64, vision bool, trigger string) bool {
	e.Hub.Publish(turnID, "status", map[string]string{"status": "compacting"})
	if err := e.compact(ctx, owner, principal, sess, turnID, client, keepFrom, vision, trigger, ""); err != nil {
		if ctx.Err() == nil {
			e.Log.Warn("compaction failed", "session", sess.ID, "trigger", trigger, "err", err)
			e.Hub.Publish(turnID, "status", map[string]string{"status": "running", "detail": "compacting the conversation failed: going on without it"})
		}
		return false
	}
	e.Hub.Publish(turnID, "compacted", map[string]string{"trigger": trigger})
	return true
}

// Compact summarizes a conversation's messages since its last compaction, by hand, and returns the conversation as
// it is then. focus (optional) says what the summary should keep in particular. It waits for the model. While a
// turn runs or waits for approvals in the conversation, it is ErrBusy.
func (e *Engine) Compact(ctx context.Context, owner, sessionID, focus string) (store.Session, error) {
	sess, err := e.Store.Session(ctx, owner, sessionID)
	if err != nil {
		return sess, err
	}
	if err := e.startCompacting(ctx, sess.ID); err != nil {
		return sess, err
	}
	defer e.stopCompacting(sess.ID)
	client := e.client(ctx, "").WithReasoning(cmp.Or(sess.Reasoning, e.ReasoningDefault))
	vision := e.Vision != nil && e.Vision(client.Primary.Model)
	if err := e.compact(ctx, owner, sess.Principal, sess, "", client, 0, vision, "manual", focus); err != nil {
		return sess, err
	}
	return e.Store.Session(ctx, owner, sess.ID)
}

// startCompacting marks a conversation as being compacted by hand, unless a turn runs or waits in it.
func (e *Engine) startCompacting(ctx context.Context, sessionID string) error {
	e.admit.Lock()
	defer e.admit.Unlock()
	if e.isCompacting(sessionID) {
		return ErrCompacting
	}
	turns, err := e.Store.Turns(ctx, sessionID)
	if err != nil {
		return err
	}
	for _, t := range turns {
		if t.Status == "running" || t.Status == "waiting" {
			return ErrBusy
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.compacting == nil {
		e.compacting = map[string]bool{}
	}
	e.compacting[sessionID] = true
	return nil
}

func (e *Engine) stopCompacting(sessionID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.compacting, sessionID)
}

func (e *Engine) isCompacting(sessionID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.compacting[sessionID]
}

// Delete deletes a conversation for good: its messages, turns, tool calls and approvals. A turn that runs or waits
// in it is cancelled first. The audit log keeps what happened.
func (e *Engine) Delete(ctx context.Context, owner, sessionID string) error {
	sess, err := e.Store.Session(ctx, owner, sessionID)
	if err != nil {
		return err
	}
	if e.isCompacting(sess.ID) {
		return ErrCompacting
	}
	turns, err := e.Store.Turns(ctx, sess.ID)
	if err != nil {
		return err
	}
	for _, t := range turns {
		if t.Status == "running" || t.Status == "waiting" {
			_ = e.Cancel(ctx, owner, t.ID)
		}
	}
	if err := e.Store.DeleteSession(ctx, owner, sess.ID); err != nil {
		return err
	}
	e.audit(ctx, owner, sess.Principal, sess.ID, "", "session.delete", "", map[string]any{"title": sess.Title, "turns": len(turns)})
	return nil
}

// ErrNothingToRetry: no user message since the last compaction to answer again.
var ErrNothingToRetry = errors.New("there is no message to answer again since the conversation was last compacted")

// Retry answers the conversation's last user message again: what came after it (the answer, its tool calls and
// their results) is deleted and a new turn starts. It returns the new turn's id.
func (e *Engine) Retry(ctx context.Context, owner, sessionID, principal string) (string, error) {
	sess, err := e.Store.Session(ctx, owner, sessionID)
	if err != nil {
		return "", err
	}
	msgs, err := e.Store.MessagesBetween(ctx, sess.ID, sess.SummaryBefore, 0, 0)
	if err != nil {
		return "", err
	}
	var last *store.Message
	for i := len(msgs) - 1; i >= 0 && last == nil; i-- {
		if msgs[i].Role == "user" {
			last = &msgs[i]
		}
	}
	if last == nil {
		return "", ErrNothingToRetry
	}
	turnID, err := e.newTurn(ctx, owner, principal, sess)
	if err != nil {
		return "", err
	}
	if err := e.Store.DeleteMessagesAfter(ctx, sess.ID, last.ID); err != nil {
		return "", err
	}
	dropped := 0
	for _, m := range msgs {
		if m.ID > last.ID {
			dropped++
		}
	}
	e.audit(ctx, owner, principal, sess.ID, turnID, "turn.retry", "", map[string]any{"message": last.ID, "dropped": dropped})
	e.spawn(owner, sess.ID, turnID, principal)
	return turnID, nil
}
