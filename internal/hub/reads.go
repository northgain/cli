package hub

import (
	"context"
	_ "embed"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/request"
)

// workerNotice goes with all that is read of a worker, since its text may try to pass for the user's.
//
//go:embed notice_worker.txt
var workerNotice string

type logsInput struct {
	Worker string `json:"worker" jsonschema:"one of your workers, as ng_siblings names it"`
	Before string `json:"before,omitempty" jsonschema:"what the last page gave as older, for the page before it. Leave it out for the newest page"`
}

type workersView struct {
	Notice   string       `json:"notice" jsonschema:"whose words these are"`
	Workers  []workerView `json:"workers"`
	Left     int          `json:"left,omitempty" jsonschema:"how many more workers you have, left out to keep the answer short. ng_siblings names them all"`
	MayStart *int         `json:"may_start,omitempty" jsonschema:"how many more workers may start now, for every orchestrator on the user's Mac together. It is left out when ng could not tell"`
	Problems []problem    `json:"problems,omitempty"`
}

type workerView struct {
	Worker    string       `json:"worker"`
	State     string       `json:"state" jsonschema:"working, blocked, waiting (it has not worked yet), done, running (ng cannot tell what it does), stopped, failed, or gone (its container is no longer there)"`
	BlockedOn string       `json:"blocked_on,omitempty" jsonschema:"question or error"`
	Message   string       `json:"message,omitempty" jsonschema:"the question or error on its screen. Only a person answers a question there"`
	Ticket    string       `json:"ticket,omitempty"`
	Title     string       `json:"title,omitempty" jsonschema:"the title of its ticket"`
	Repos     []repoOnView `json:"repos,omitempty" jsonschema:"each repo it clones, and what it has checked out there"`
	Unread    string       `json:"unread,omitempty" jsonschema:"what ng could not read of it"`
}

type repoOnView struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch,omitempty"`
	Commit string `json:"commit,omitempty" jsonschema:"the commit it has checked out on no branch"`
	Unread string `json:"unread,omitempty" jsonschema:"why ng does not know its branch"`
}

type logView struct {
	Notice    string      `json:"notice" jsonschema:"whose words these are"`
	Screen    []string    `json:"screen,omitempty" jsonschema:"the last lines its screen shows now, only on the newest page and while it runs"`
	ScreenCut bool        `json:"screen_cut,omitempty" jsonschema:"whether the ends of the screen's long lines were left out"`
	Entries   []entryView `json:"entries" jsonschema:"what was said and done, newest first"`
	Older     string      `json:"older,omitempty" jsonschema:"give it as before for the next older page. It is left out on the last page"`
	LeftOut   int         `json:"left_out,omitempty" jsonschema:"how many bytes of the conversation are older still, which ng does not read"`
	Problems  []problem   `json:"problems,omitempty"`
}

type entryView struct {
	Speaker   string   `json:"speaker,omitempty" jsonschema:"person for what was typed to the worker, by the user or by ng, or agent for what the worker said"`
	Text      string   `json:"text,omitempty"`
	Tool      string   `json:"tool,omitempty" jsonschema:"the tool the worker ran, in place of a speaker"`
	Input     string   `json:"input,omitempty" jsonschema:"what the tool was given, on one line"`
	Output    []string `json:"output,omitempty" jsonschema:"the first lines the tool answered"`
	LinesLeft int      `json:"lines_left,omitempty" jsonschema:"how many more lines the tool answered"`
	Cut       bool     `json:"cut,omitempty" jsonschema:"whether the end of a long text was left out"`
}

type diffView struct {
	Notice   string         `json:"notice" jsonschema:"whose words these are"`
	Repos    []repoDiffView `json:"repos"`
	Problems []problem      `json:"problems,omitempty"`
}

type repoDiffView struct {
	Repo        string     `json:"repo"`
	Default     string     `json:"default,omitempty" jsonschema:"the default branch the changes are compared to"`
	Commits     partView   `json:"commits" jsonschema:"the commits that are not on the default branch, and what they change"`
	Uncommitted partView   `json:"uncommitted" jsonschema:"the changes not committed yet"`
	Untracked   *cloneList `json:"untracked,omitempty" jsonschema:"the files git does not track"`
}

type partView struct {
	Text   string `json:"text,omitempty"`
	Cut    bool   `json:"cut,omitempty" jsonschema:"whether the end was left out to keep the answer short"`
	Failed string `json:"failed,omitempty" jsonschema:"what git said when ng could not read this part"`
}

func (h Hub) addWorkers(server *mcp.Server, caller ng.HubAgent) {
	tool := &mcp.Tool{
		Name:        "ng_workers",
		Description: "List your workers: what each is doing, the question or error it is blocked on, its ticket and its branches, and how many more workers may start.",
	}
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, workersView, error) {
		answer, err := h.answered(ctx, tool.Name, request.AskInput{Caller: caller, Worker: caller.Target, Action: ng.RequestWorkers})
		if err != nil {
			return nil, workersView{}, err
		}
		view := workersView{Notice: workerNotice, Workers: []workerView{}, Problems: problemViews(answer.Problems)}
		if answer.Team == nil {
			return nil, view, nil
		}
		view.Left, view.MayStart = answer.Team.Left, answer.Team.MayStart
		for _, w := range answer.Team.Workers {
			one := workerView{Worker: w.Worker, State: string(w.State), BlockedOn: string(w.BlockedOn), Message: w.Message, Ticket: w.Ticket, Title: w.Title, Unread: w.Unread}
			for _, r := range w.Repos {
				one.Repos = append(one.Repos, repoOnView{Repo: r.Repo, Branch: r.Branch, Commit: r.Commit, Unread: r.Unread})
			}
			view.Workers = append(view.Workers, one)
		}
		return nil, view, nil
	})
}

func (h Hub) addLogs(server *mcp.Server, caller ng.HubAgent) {
	tool := &mcp.Tool{
		Name:        "ng_logs",
		Description: "Read the conversation of a worker of yours, newest first, a page at a time, and what its screen shows now. It reads a stopped worker too, and never wakes, starts or types to one.",
	}
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in logsInput) (*mcp.CallToolResult, logView, error) {
		answer, err := h.answered(ctx, tool.Name, request.AskInput{Caller: caller, Worker: in.Worker, Action: ng.RequestLogs, Before: in.Before})
		if err != nil {
			return nil, logView{}, err
		}
		view := logView{Notice: workerNotice, Entries: []entryView{}, Problems: problemViews(answer.Problems)}
		if answer.Log == nil {
			return nil, view, nil
		}
		view.Screen, view.ScreenCut, view.Older, view.LeftOut = answer.Log.Screen, answer.Log.ScreenCut, answer.Log.Older, answer.Log.LeftOut
		for _, e := range answer.Log.Entries {
			one := entryView{Cut: e.Cut}
			if e.Words != nil {
				one.Speaker, one.Text = string(e.Words.Speaker), e.Words.Text
			}
			if e.Tool != nil {
				one.Tool, one.Input, one.Output, one.LinesLeft = e.Tool.Name, e.Tool.Input, e.Tool.Output, e.Tool.LinesLeft
			}
			view.Entries = append(view.Entries, one)
		}
		return nil, view, nil
	})
}

func (h Hub) addDiff(server *mcp.Server, caller ng.HubAgent) {
	tool := &mcp.Tool{
		Name:        "ng_diff",
		Description: "Read what a worker of yours changed: in each repo it clones, its commits that are not on the default branch, its changes not committed, and its new files. It reads a stopped worker too, and never wakes, starts or types to one.",
	}
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in workerInput) (*mcp.CallToolResult, diffView, error) {
		answer, err := h.answered(ctx, tool.Name, request.AskInput{Caller: caller, Worker: in.Worker, Action: ng.RequestDiff})
		if err != nil {
			return nil, diffView{}, err
		}
		view := diffView{Notice: workerNotice, Repos: []repoDiffView{}, Problems: problemViews(answer.Problems)}
		if answer.Changes == nil {
			return nil, view, nil
		}

		for _, r := range answer.Changes.Repos {
			view.Repos = append(view.Repos, repoDiffView{Repo: r.Repo, Default: r.Default, Commits: partView(r.Commits), Uncommitted: partView(r.Uncommitted), Untracked: listView(r.Untracked)})
		}
		return nil, view, nil
	})
}
