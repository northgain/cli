package hub

import (
	"context"
	_ "embed"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/message"
	"github.com/northgain/cli/internal/ng"
)

// notice goes with every message an agent reads, since its text may try to pass for the user's.
//
//go:embed notice.txt
var notice string

// hubNotice goes with a message of the hub's own in its place.
//
//go:embed notice_hub.txt
var hubNotice string

type sendInput struct {
	To   string `json:"to" jsonschema:"the agent to send it to, as ng_siblings names it"`
	Text string `json:"text" jsonschema:"what to say, at most 64 KiB"`
}

type answerInput struct {
	Question int64  `json:"question" jsonschema:"the ID of the question, as ng_inbox gives it"`
	Text     string `json:"text" jsonschema:"the answer, at most 64 KiB"`
}

type ackInput struct {
	Message int64 `json:"message" jsonschema:"the ID of the message, as ng_inbox gives it"`
}

type kept struct {
	ID int64 `json:"id" jsonschema:"the ID of what was sent"`
}

type entry struct {
	ID       int64     `json:"id" jsonschema:"the ID that ng_answer or ng_ack takes"`
	Kind     string    `json:"kind" jsonschema:"question, answered with ng_answer; message or answer, closed with ng_ack"`
	Question int64     `json:"question,omitempty" jsonschema:"for an answer, the ID of the question it answers"`
	From     string    `json:"from" jsonschema:"the agent that sent it, or hub for a report of the hub's own"`
	Text     string    `json:"text" jsonschema:"what the agent wrote"`
	SentAt   time.Time `json:"sent_at" jsonschema:"when it was sent"`
	Notice   string    `json:"notice" jsonschema:"whose words these are"`
}

type inbox struct {
	Messages []entry `json:"messages" jsonschema:"the oldest of what was sent to you and is still open, as much as one look holds"`
	More     bool    `json:"more,omitempty" jsonschema:"more wait behind these: close some, then call ng_inbox again"`
}

// entryOf is how a message reaches an agent: with the notice that its words are another agent's, or the hub's.
func entryOf(m ng.HubMessage) entry {
	notice := notice
	if m.From == ng.HubSender {
		notice = hubNotice
	}
	return entry{ID: m.ID, Kind: string(m.Kind), Question: m.Question, From: m.From, Text: m.Text, SentAt: m.SentAt, Notice: notice}
}

func (h Hub) addMessage(server *mcp.Server, caller ng.HubAgent) {
	h.addSend(server, caller, &mcp.Tool{
		Name:        "ng_message",
		Description: "Tell an agent you may reach something that needs no answer. It stays in its inbox until it acknowledges it with ng_ack.",
	}, false)
}

func (h Hub) addAsk(server *mcp.Server, caller ng.HubAgent) {
	h.addSend(server, caller, &mcp.Tool{
		Name:        "ng_ask",
		Description: "Ask an agent you may reach a question. This returns at once; the answer arrives in your ng_inbox.",
	}, true)
}

func (h Hub) addSend(server *mcp.Server, caller ng.HubAgent, tool *mcp.Tool, question bool) {
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in sendInput) (*mcp.CallToolResult, kept, error) {
		result, err := h.send.Run(ctx, message.SendInput{Caller: caller, To: in.To, Text: in.Text, Question: question, At: h.clock()})
		if err != nil {
			return nil, kept{}, h.refusal(ctx, caller, tool.Name, err)
		}
		return nil, kept{ID: result.ID}, nil
	})
}

func (h Hub) addAnswer(server *mcp.Server, caller ng.HubAgent) {
	tool := &mcp.Tool{
		Name:        "ng_answer",
		Description: "Answer a question sent to you, once. The answer goes to the agent that asked.",
	}
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in answerInput) (*mcp.CallToolResult, kept, error) {
		result, err := h.answer.Run(ctx, message.AnswerInput{Caller: caller, Question: in.Question, Text: in.Text, At: h.clock()})
		if err != nil {
			return nil, kept{}, h.refusal(ctx, caller, tool.Name, err)
		}
		return nil, kept{ID: result.ID}, nil
	})
}

func (h Hub) addInbox(server *mcp.Server, caller ng.HubAgent) {
	tool := &mcp.Tool{
		Name:        "ng_inbox",
		Description: "List the questions and messages sent to you that are still open, oldest first. Each stays until you close it: a question with ng_answer, anything else with ng_ack.",
	}
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, inbox, error) {
		result, err := h.inbox.Run(ctx, message.InboxInput{Caller: caller, At: h.clock()})
		if err != nil {
			return nil, inbox{}, h.refusal(ctx, caller, tool.Name, err)
		}
		// The tool's schema says messages is a list, which JSON's null is not.
		entries := []entry{}
		for _, m := range result.Messages {
			entries = append(entries, entryOf(m))
		}
		return nil, inbox{Messages: entries, More: result.More}, nil
	})
}

func (h Hub) addAck(server *mcp.Server, caller ng.HubAgent) {
	tool := &mcp.Tool{
		Name:        "ng_ack",
		Description: "Acknowledge a message or an answer sent to you, which takes it out of your inbox.",
	}
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in ackInput) (*mcp.CallToolResult, struct{}, error) {
		if err := h.ack.Run(ctx, message.AckInput{Caller: caller, Message: in.Message, At: h.clock()}); err != nil {
			return nil, struct{}{}, h.refusal(ctx, caller, tool.Name, err)
		}
		return nil, struct{}{}, nil
	})
}
