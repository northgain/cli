package hub

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/message"
	"github.com/northgain/cli/internal/ng"
)

var errFailed = errors.New("the hub could not do it; try again, and tell the user if it keeps failing")

type tool struct {
	roles []ng.HubRole
	add   func(server *mcp.Server, caller ng.HubAgent)
}

func (h Hub) tools() []tool {
	everyone := []ng.HubRole{ng.RoleWorker, ng.RoleOrchestrator}
	orchestrators := []ng.HubRole{ng.RoleOrchestrator}
	return []tool{
		{roles: everyone, add: h.addSiblings},
		{roles: everyone, add: h.addMessage},
		{roles: everyone, add: h.addAsk},
		{roles: everyone, add: h.addAnswer},
		{roles: everyone, add: h.addInbox},
		{roles: everyone, add: h.addAck},
		{roles: orchestrators, add: h.addRequestStart},
		{roles: orchestrators, add: h.addRequestStop},
		{roles: orchestrators, add: h.addRequestRestart},
		{roles: orchestrators, add: h.addRequestRemove},
		{roles: orchestrators, add: h.addWorkers},
		{roles: orchestrators, add: h.addLogs},
		{roles: orchestrators, add: h.addDiff},
		{roles: orchestrators, add: h.addChildren},
	}
}

// refusal gives a tool's caller a refusal as its one fixed sentence, dropping what wrapped it, so two causes of one refusal read alike.
// Anything else is logged, and the caller is told only that the hub failed.
func (h Hub) refusal(ctx context.Context, caller ng.HubAgent, tool string, err error) error {
	for _, r := range []error{ng.ErrNoSuchAgent, ng.ErrNoOpenQuestion, ng.ErrNoOpenMessage, ng.ErrEmptyText, ng.ErrTextTooLong, ng.ErrTooManyRequests, ng.ErrTooManyWaiting, ng.ErrStillAsked, ng.ErrRequestGone} {
		if errors.Is(err, r) {
			return r
		}
	}
	// A caller that hung up is no fault of the hub's.
	if ctx.Err() == nil {
		h.log().ErrorContext(ctx, "answer "+tool, "caller", caller.Target, "error", err)
	}
	return errFailed
}

type siblings struct {
	Orchestrator string   `json:"orchestrator,omitempty" jsonschema:"the caller's orchestrator, when it is a worker that has one"`
	Workers      []string `json:"workers" jsonschema:"the other workers of the caller's team: an orchestrator's workers, or a worker's siblings"`
}

// addSiblings takes no input, so a caller can ask only about itself.
func (h Hub) addSiblings(server *mcp.Server, caller ng.HubAgent) {
	tool := &mcp.Tool{
		Name:        "ng_siblings",
		Description: "List the agents you may reach: your orchestrator and its other workers, or, for an orchestrator, its workers.",
	}
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, siblings, error) {
		found, err := h.siblings.Run(ctx, message.SiblingsInput{Caller: caller})
		if err != nil {
			return nil, siblings{}, h.refusal(ctx, caller, tool.Name, err)
		}
		// The tool's schema says workers is a list, which JSON's null is not.
		workers := found.Workers
		if workers == nil {
			workers = []string{}
		}
		return nil, siblings{Orchestrator: found.Orchestrator, Workers: workers}, nil
	})
}
