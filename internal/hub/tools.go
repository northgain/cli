package hub

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/message"
	"github.com/northgain/cli/internal/ng"
)

// tool is one of the hub's tools, and the roles that may see and call it.
type tool struct {
	roles []ng.HubRole
	add   func(server *mcp.Server, caller ng.HubAgent)
}

// tools are every tool the hub serves.
func (h Hub) tools() []tool {
	return []tool{
		{roles: []ng.HubRole{ng.RoleWorker, ng.RoleOrchestrator}, add: h.addSiblings},
	}
}

// siblings is what ng_siblings answers.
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
			return nil, siblings{}, fmt.Errorf("the hub could not find your siblings")
		}
		workers := found.Workers
		if workers == nil {
			workers = []string{}
		}
		return nil, siblings{Orchestrator: found.Orchestrator, Workers: workers}, nil
	})
}
