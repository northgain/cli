package hub

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/message"
	"github.com/northgain/cli/internal/ng"
)

var errNoSiblings = errors.New("the hub could not find your siblings")

type tool struct {
	roles []ng.HubRole
	add   func(server *mcp.Server, caller ng.HubAgent)
}

func (h Hub) tools() []tool {
	everyone := []ng.HubRole{ng.RoleWorker, ng.RoleOrchestrator}
	return []tool{
		{roles: everyone, add: h.addSiblings},
		{roles: everyone, add: h.addMessage},
		{roles: everyone, add: h.addAsk},
		{roles: everyone, add: h.addAnswer},
		{roles: everyone, add: h.addInbox},
		{roles: everyone, add: h.addAck},
	}
}

type siblings struct {
	Orchestrator string   `json:"orchestrator,omitempty" jsonschema:"the caller's orchestrator, when it is a worker that has one"`
	Workers      []string `json:"workers" jsonschema:"the other workers of the caller's team: an orchestrator's workers, or a worker's siblings"`
}

// addSiblings takes no input, so a caller can ask only about itself.
func (h Hub) addSiblings(server *mcp.Server, caller ng.HubAgent) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "ng_siblings",
		Description: "List the agents you may reach: your orchestrator and its other workers, or, for an orchestrator, its workers.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, siblings, error) {
		found, err := h.Siblings.Run(ctx, message.SiblingsInput{Caller: caller})
		if err != nil {
			h.log().ErrorContext(ctx, "answer ng_siblings", "caller", caller.Target, "error", err)
			return nil, siblings{}, errNoSiblings
		}
		// The tool's schema says workers is a list, which JSON's null is not.
		workers := found.Workers
		if workers == nil {
			workers = []string{}
		}
		return nil, siblings{Orchestrator: found.Orchestrator, Workers: workers}, nil
	})
}
