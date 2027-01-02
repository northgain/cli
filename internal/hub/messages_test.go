package hub

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/store"
)

func TestHub_AWorkerAsksItsOrchestratorAndReadsTheAnswer(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	asker := connect(t, hub.url, tokenOf(worker), protocols()[0])
	orchestrator := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])

	question := sent(t, call(t, asker, "ng_ask", map[string]any{"to": splitEpic, "text": "Which table holds questions?"}))
	asked := inboxOf(t, orchestrator)
	answer := sent(t, call(t, orchestrator, "ng_answer", map[string]any{"question": question, "text": "The messages table."}))
	answered := inboxOf(t, orchestrator)
	replies := inboxOf(t, asker)
	acked := call(t, asker, "ng_ack", map[string]any{"message": answer})
	read := inboxOf(t, asker)

	wantAsked := entry{ID: question, Kind: "question", From: worker, Text: "Which table holds questions?", SentAt: calledAt(), Notice: notice}
	if len(asked.Messages) != 1 || asked.Messages[0] != wantAsked {
		t.Errorf("the orchestrator's inbox = %+v, want only %+v", asked.Messages, wantAsked)
	}
	if len(answered.Messages) != 0 {
		t.Errorf("the orchestrator's inbox once it answered = %+v, want it empty", answered.Messages)
	}
	wantReply := entry{ID: answer, Kind: "answer", Question: question, From: splitEpic, Text: "The messages table.", SentAt: calledAt(), Notice: notice}
	if len(replies.Messages) != 1 || replies.Messages[0] != wantReply {
		t.Errorf("the asker's inbox = %+v, want only %+v", replies.Messages, wantReply)
	}
	if acked.IsError || len(read.Messages) != 0 {
		t.Errorf("ng_ack = %+v, then the inbox = %+v, want the answer closed", acked.Content, read.Messages)
	}
}

func TestHub_SaysEachMessageIsAnAgentsWordsAndNotTheUsers(t *testing.T) {
	if !strings.Contains(notice, "another agent") || !strings.Contains(notice, "not the user") {
		t.Errorf("notice = %q, want it to say the words are another agent's, not the user's", notice)
	}
}

func TestHub_RefusesASecondAnswerAndAnAnswerToAnothersQuestion(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	asker := connect(t, hub.url, tokenOf(worker), protocols()[0])
	orchestrator := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])
	other := connect(t, hub.url, tokenOf(sibling), protocols()[0])
	question := sent(t, call(t, asker, "ng_ask", map[string]any{"to": splitEpic, "text": "Ready to merge?"}))

	byAnother := call(t, other, "ng_answer", map[string]any{"question": question, "text": "Yes."})
	first := call(t, orchestrator, "ng_answer", map[string]any{"question": question, "text": "Yes."})
	second := call(t, orchestrator, "ng_answer", map[string]any{"question": question, "text": "Yes, again."})

	if first.IsError {
		t.Fatalf("the first answer was refused: %+v", first.Content)
	}
	for name, result := range map[string]*mcp.CallToolResult{"an answer to another's question": byAnother, "a second answer": second} {
		if got := refused(t, result); got != ng.ErrNoOpenQuestion.Error() {
			t.Errorf("%s: %q, want %q", name, got, ng.ErrNoOpenQuestion)
		}
	}
	if replies := inboxOf(t, asker); len(replies.Messages) != 1 || replies.Messages[0].Text != "Yes." {
		t.Errorf("the asker's inbox = %+v, want only the first answer", replies.Messages)
	}
}

func TestHub_RefusesAnAgentOutOfReachInTheWordsOfOneThatDoesNotExist(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	session := connect(t, hub.url, tokenOf(worker), protocols()[0])

	outOfReach := call(t, session, "ng_message", map[string]any{"to": otherWorker, "text": "Hello"})
	missing := call(t, session, "ng_message", map[string]any{"to": "nobody", "text": "Hello"})

	for name, result := range map[string]*mcp.CallToolResult{"an agent out of reach": outOfReach, "an agent that does not exist": missing} {
		if got := refused(t, result); got != ng.ErrNoSuchAgent.Error() {
			t.Errorf("%s: %q, want %q", name, got, ng.ErrNoSuchAgent)
		}
	}
}

func TestHub_RefusesEmptyTextInItsOwnWords(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	session := connect(t, hub.url, tokenOf(worker), protocols()[0])

	result := call(t, session, "ng_message", map[string]any{"to": splitEpic, "text": ""})

	if got := refused(t, result); got != ng.ErrEmptyText.Error() {
		t.Errorf("an empty message: %q, want %q", got, ng.ErrEmptyText)
	}
}

func TestHub_AMessageSentBeforeTheHubRestartedIsStillInTheInbox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db")
	before := openStoreAt(t, path)
	first := newTestHubOn(t, before, Hub.tools)
	sender := connect(t, first.url, tokenOf(splitEpic), protocols()[0])
	id := sent(t, call(t, sender, "ng_message", map[string]any{"to": worker, "text": "Rebase on main."}))
	if err := first.stop(); err != nil {
		t.Fatal(err)
	}
	if err := before.Close(); err != nil {
		t.Fatal(err)
	}

	after, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := after.Close(); err != nil {
			t.Error(err)
		}
	})
	second := newTestHubOn(t, after, Hub.tools)
	inbox := inboxOf(t, connect(t, second.url, tokenOf(worker), protocols()[0]))

	if len(inbox.Messages) != 1 || inbox.Messages[0].ID != id || inbox.Messages[0].Text != "Rebase on main." {
		t.Errorf("the inbox after a restart = %+v, want message %d", inbox.Messages, id)
	}
}

func TestRefusal_PassesOnARefusalAloneAndLogsAnythingElse(t *testing.T) {
	var logged bytes.Buffer
	h := Hub{logger: slog.New(slog.NewTextHandler(&logged, nil))}
	broken := errors.New("disk I/O error")

	refusedErr := h.refusal(t.Context(), ng.HubAgent{Target: worker}, "ng_ack", errors.Join(errors.New("acknowledge message 9"), ng.ErrNoOpenMessage))
	failedErr := h.refusal(t.Context(), ng.HubAgent{Target: worker}, "ng_ack", broken)

	if refusedErr == nil || refusedErr.Error() != ng.ErrNoOpenMessage.Error() {
		t.Errorf("a refusal became %v, want only %q", refusedErr, ng.ErrNoOpenMessage)
	}
	if !errors.Is(failedErr, errFailed) || strings.Contains(failedErr.Error(), broken.Error()) {
		t.Errorf("a store failure became %v, want only %q", failedErr, errFailed)
	}
	if !strings.Contains(logged.String(), broken.Error()) || strings.Contains(logged.String(), ng.ErrNoOpenMessage.Error()) {
		t.Errorf("logged %q, want the store failure alone", logged.String())
	}
}

func call(t *testing.T, session *mcp.ClientSession, name string, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return result
}

func structured[T any](t *testing.T, result *mcp.CallToolResult) T {
	t.Helper()
	var got T
	if result.IsError {
		t.Fatalf("the call failed: %+v", result.Content)
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func sent(t *testing.T, result *mcp.CallToolResult) int64 {
	t.Helper()
	return structured[kept](t, result).ID
}

func inboxOf(t *testing.T, session *mcp.ClientSession) inbox {
	t.Helper()
	return structured[inbox](t, call(t, session, "ng_inbox", nil))
}

// refused returns what the hub told the caller of a refused call.
func refused(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	if !result.IsError || len(result.Content) != 1 {
		t.Fatalf("the call was not refused: %+v", result)
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("the refusal is not text: %+v", result.Content[0])
	}
	return text.Text
}

func TestHub_InboxSaysWhenMoreWaitThanOneLookHolds(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	sender := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])
	for _, text := range []string{strings.Repeat("a", ng.MostInbox), "Rebased."} {
		sent(t, call(t, sender, "ng_message", map[string]any{"to": worker, "text": text}))
	}

	got := inboxOf(t, connect(t, hub.url, tokenOf(worker), protocols()[0]))

	if len(got.Messages) != 1 || !got.More {
		t.Errorf("the inbox held %d messages, more %t; want one, and more", len(got.Messages), got.More)
	}
}

// TestHub_AnInboxEntryIsNoLargerThanItsMessageSaysItIs keeps ng.HubMessage.InboxSize true to the entry and notice this package sends.
func TestHub_AnInboxEntryIsNoLargerThanItsMessageSaysItIs(t *testing.T) {
	m := ng.HubMessage{ID: 1<<63 - 1, Kind: ng.MessageQuestion, Question: 1<<63 - 1, From: "301", Text: "Which \"table\"?\n\x01",
		SentAt: time.Date(2026, 12, 31, 23, 59, 59, 999999999, time.FixedZone("", -12*3600))}

	encoded, err := json.Marshal(entryOf(m))
	if err != nil {
		t.Fatal(err)
	}

	if len(encoded) > m.InboxSize() {
		t.Errorf("an inbox entry is %d bytes, but its message says %d: raise ng's inboxEntry, or shorten notice.txt or entry", len(encoded), m.InboxSize())
	}
}

func TestHub_ItsOwnReportComesFromHubWithANoticeOfItsOwn(t *testing.T) {
	kept := openStoreAt(t, filepath.Join(t.TempDir(), "hub.db"))
	hub := newTestHubOn(t, kept, Hub.tools)
	sender := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])
	id := sent(t, call(t, sender, "ng_message", map[string]any{"to": worker, "text": "Rebase on main."}))
	if err := kept.ReportMessage(t.Context(), id, "It was not acknowledged.", calledAt()); err != nil {
		t.Fatal(err)
	}

	told := inboxOf(t, sender)
	if len(told.Messages) != 1 {
		t.Fatalf("the sender's inbox = %+v, want the report alone", told.Messages)
	}
	replied := call(t, sender, "ng_message", map[string]any{"to": ng.HubSender, "text": "Thanks."})
	acked := call(t, sender, "ng_ack", map[string]any{"message": told.Messages[0].ID})

	want := entry{ID: told.Messages[0].ID, Kind: "message", From: "hub", Text: "It was not acknowledged.", SentAt: calledAt(), Notice: hubNotice}
	if told.Messages[0] != want || strings.Contains(hubNotice, "named in from") {
		t.Errorf("the sender read %+v, want %+v", told.Messages[0], want)
	}
	if refused(t, replied) != ng.ErrNoSuchAgent.Error() || acked.IsError {
		t.Errorf("a reply gave %+v and ng_ack %+v, want the reply refused and the report closed", replied.Content, acked.Content)
	}
}
