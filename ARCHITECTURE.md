# ng architecture

Grilled 2026-12-15.
This document defines how the `ng` binary is built: its layers, what each layer owns, and the patterns every package follows.
What ng does is in `docs/project.md` and `docs/requirements.md`.
Code-level rules that apply everywhere live in `CODING_STANDARDS.md`.

## The stack

Decided 2026-12-15.
Each layer may import the layers below it, never above.

| # | Layer | Owns | Never |
| --- | --- | --- | --- |
| 5 | `cmd/ng` | Wiring: build adapters, hand them to commands | Logic |
| 4 | Commands | Flags, calling one use case, rendering text or `--json`, exit codes | Docker, GitHub, files, decisions |
| 3 | Use cases | One verb each (`start`, `stop`, `setup`): the order of steps and when to stop | Printing, reading flags or env, naming Docker or GitHub |
| 2 | Adapters | One outside thing each: Docker, tracker, harness, Keychain, config files, store | Importing each other, deciding anything |
| 1 | Domain | Pure types and rules: agent names, desired and actual state, what differs | Any I/O, any import outside the standard library |
| 0 | `command.Runner` | Starting processes | Everything else |

Corrected 2026-12-15: the domain sits below the adapters, because an adapter returns domain types.
The exact imports each package may make:

- `internal/ng` imports only the standard library.
  `internal/ng/ngtest`, which holds fakes of the interfaces `internal/ng` declares, and of those several use-case packages declare alike, for the tests of every layer, imports only `internal/ng` and the standard library.
- `internal/command` imports only the standard library.
  `internal/command/commandtest`, the fake `command.Runner` every adapter's tests use, imports only `internal/command` and the standard library.
- An adapter imports `internal/ng` and `internal/command`, never another adapter.
  `internal/docker/image/activity` is not part of the `ng` binary: it is a program of its own, compiled inside `ng-base`, so it imports only the standard library and starts the harness itself.
  `internal/config` alone imports `github.com/BurntSushi/toml`, which reads the settings file; `docs/adr/0005-burntsushi-toml-for-settings.md` says why.
  `internal/brainindex` and `internal/store` also import `internal/sqlitefile`, which opens a SQLite file only ng writes and imports only the standard library and `modernc.org/sqlite`.
  `internal/config`, `internal/install` and `internal/launchd` also import `internal/atomicfile`, which writes a file whole and imports only the standard library.
  `internal/sqlitefile` alone imports `modernc.org/sqlite`, which is the engine behind the brain's index and the hub's store; `docs/adr/0006-modernc-sqlite-for-the-brain-index.md` says why.
  The tests of a harness alone import `internal/harness/harnesstest`, which holds what every harness's tests share.
- A use-case package imports `internal/ng`, never an adapter and never another use-case package. It reaches both through the interfaces it declares.
- `internal/cli`, `internal/screen`, `internal/hub` and `internal/runner` import use-case packages and `internal/ng`, never each other.
  `internal/cli` alone imports `golang.org/x/term`, which reads a secret from the terminal without showing it; `docs/adr/0004-x-term-for-reading-a-secret.md` says why.
  `internal/hub` alone imports `github.com/modelcontextprotocol/go-sdk`, which serves MCP to agents over HTTP; `docs/adr/0012-mcp-go-sdk-for-the-hub.md` says why.
  The tests of `internal/hub` alone also import `internal/store`, because the hub is tested over real HTTP and a real SQLite store.
  `internal/screen` alone imports `charm.land/bubbletea/v2`, which runs the screen, `charm.land/lipgloss/v2`, which styles it, and `charm.land/cvt`, which emulates the terminal an agent's session is drawn from; `docs/adr/0008-bubble-tea-for-the-screen.md`, `0009-lip-gloss-for-styling-the-screen.md` and `0010-cvt-for-a-live-session.md` say why.
  Outside tests it alone imports `github.com/creack/pty`, which opens the pseudo-terminal a session runs on; any package's tests may import it, to hand a process a terminal. `docs/adr/0003-creack-pty-for-pseudo-terminals.md` says why.
- `internal/terminaltest`, which only tests import, imports the standard library and `github.com/creack/pty`.
- The root package, `source`, embeds ng's own source, which the hub's image is compiled from, so `go run` and `go build` carry it. It imports only the standard library, and only `cmd/ng` imports it. Its tests are the checks of the whole repo, and import `internal/command`.
- `cmd/ng` imports anything; it is where adapters are built and handed down.

The screen, the hub's MCP server and the `ng run` loop are edges at layer 4, beside the commands.
They call the same use cases.
The screen owns drawing, keys, and the pseudo-terminal a session runs on.

## Use cases

Decided 2026-12-15.
Every use case has this one shape.

```go
type Start struct {
    Trackers   Trackers
    Containers Containers
    Store      Store
}

type StartInput struct {
    Issue int
    Model string
}

type StartResult struct {
    Agent   ng.Agent
    Created bool
}

func (s Start) Run(ctx context.Context, in StartInput) (StartResult, error)
```

- One struct per use case, in its own file, with one public method named `Run`.
- Dependencies are interface fields, set once in `cmd/ng`.
- Input and result are plain structs.
- A use case never prints, reads a flag, or reads the environment.
- A command builds the input, calls `Run`, and renders the result.

## Go conventions win

Decided 2026-12-15.
ng follows Go's own conventions.
When a pattern from another language conflicts with one, the Go convention wins.

## Commands

Decided 2026-12-15.
Commands are built on Cobra; `docs/adr/0001-cobra-for-commands.md` says why.

```go
func newVersionCommand(version string) *cobra.Command {
    return &cobra.Command{
        Use:   "version",
        Short: "Print the version of ng",
        Args:  noArgs,
        RunE: func(cmd *cobra.Command, _ []string) error {
            ...
        },
    }
}
```

- One file per command in `internal/cli`, named for the command, holding one constructor named `new<Name>Command`.
- A nested command is named for its full path: `ng hub status` is `hub_status.go` and `newHubStatusCommand`, and `hub.go` adds its children.
- What a command needs is passed to its constructor. There are no package-level command variables and no `init`.
- Every command sets `Args`, using `noArgs` when it takes none, so a wrong argument is reported as misuse.
- A command that only holds other commands is built with `newGroupCommand`, so a mistyped subcommand fails and does not print help and succeed.
- `RunE` reads flags, builds the use case's input, calls one `Run` with `cmd.Context()` as its first argument, and renders the result to `cmd.OutOrStdout()`.
  A command that runs a long-running edge, such as `ng hub serve`, or the hub's health check `ng hub ping`, calls the function `cmd/ng` hands it in `App` in place of `Run`, as `ng` with no command calls `Live`; that function opens the adapters the edge needs and closes them once it returns.
  The hidden `ng hub agents`, `join`, `leave`, `workers`, `hand`, `watch`, `woken` and `report`, and `ng hub request take`, `begin`, `show`, `link`, `answer`, `waiting` and `decide`, which only the ng on the Mac runs in the hub's container, call the store through `OpenHubStore` in the same way: each is one read, one watch or one write of the store, with no step to order and no decision, so there is no use case between.
- A command an agent may call has a `--json` flag, and renders the same result as JSON.
- `RunE` returns an error. It never prints one and never exits.
- A use case's error becomes what `RunE` returns through `commandError` in `respond.go`: a bad name is misuse, and no one to ask exits 2, saying to pass `--yes` when the command has it, or that `--json` asks nothing.
- `RunE` ends with `respond`: it prints what the run did, then returns the run's error, so a run that failed part way still says what it changed.
  A run whose problems are diagnostics ends with `respondDiagnosed`, which fails the command only when one of them is an error.
  A run that failed before doing anything prints nothing.
- JSON is printed with `writeJSON`.
- `execute` in `cli.go` is the only place that prints an error or picks an exit code.
- Misuse (an unknown command, argument or flag) is printed with a line saying which `--help` to run.
- A menu of numbered choices is built with `menu` in `menu.go`: a page is a heading and a list of choices, each a label and the action it runs, and the page is built again after each action.
  What a page offers is decided by a pure function in `internal/ng`, such as `HarnessActions`; the menu only draws it and runs the use cases.

## Go patterns

Decided 2026-12-17.
These are the object-oriented ideas ng uses, in the shape Go gives them.
Go has no classes and no inheritance; it has types, methods, small interfaces and composition.

- **Dependency inversion.** Code depends on an interface it declares itself, listing only the methods it calls, and `cmd/ng` hands it the real thing.
  `brain.Sync` declares `Git` and never imports `internal/git`; `cmd/ng` passes it `git.New(runner)`.
- **Composition, not inheritance.** A type that needs another's behaviour holds it as a field and calls it.
  `git.CLI` holds a runner and adds git's rules around it; it does not extend `command.Runner`.
- **Methods on the type that owns the data.** A rule about a value is a method on its type, or a function in `internal/ng` beside it.
  `command.Result.Complaint` says why a process failed; no caller digs through `Stderr` itself.
- **Constructors.** A type whose zero value is not usable has one `New` that every caller uses: `git.New`, `keychain.New`, `config.New`.
- **Values over options.** A behaviour that varies takes a value, a field or a parameter, never a wrapper type or a copy.
  A question's wording is an argument, not a second asker type.

## Building blocks

Decided 2026-12-17.
Each job below has one building block.
New code that does one of these jobs uses the block, or extends it with a parameter or a field.
It never writes a sibling that does the same job for a different page, command or harness.
A new block that more than one caller will use is added to this table in the same pull request.

| Job | Block | Where |
| --- | --- | --- |
| Start a process | `command.Runner`: `Run`, and `RunWithOptions` for environment, input, streamed output, with `MostLine` for lines longer than 64 KiB, input held open, output kept whole, a reader or a writer streamed whole through it, or a terminal (`command.Terminal`): the user's, or one of the process's own | `internal/command` |
| Open a SQLite file only ng writes, private to its user, refusing one that is not its kind or that a newer ng wrote, and upgrading one an older ng wrote | `sqlitefile.Open`, with `sqlitefile.Schema`, `sqlitefile.ErrForeign`, `sqlitefile.ErrNewer` and `sqlitefile.Recognize` | `internal/sqlitefile` |
| Run statements in one SQLite transaction, rolled back when one fails | `sqlitefile.InTx` | `internal/sqlitefile` |
| Know who a worker's orchestrator is, and list an orchestrator's workers | `store.Store`: `OrchestratorOf`, `WorkersOf` | `internal/store` |
| Hand a worker to an orchestrator, or take it back, for the user alone: decide who can be handed to whom, move it in the hub's store in one transaction, and word what each is told | `agent.Hand` with `ng.PlanHand`, `ng.HandSnapshot`, `ng.Handover` and `ng.HubNote`, `store.Store`: `HandWorker`, `Workers`, through the hidden `ng hub hand` and `workers`, run by `docker.CLI`: `HandWorker`, `HubWorkers` | `internal/agent`, `internal/ng`, `internal/store`, `internal/docker`, `internal/cli` |
| Close the questions an agent's move or removal leaves no one to answer, and tell each asker still there | `settleOutOfReach` with `ng.Unanswerable`, in the transaction that moves the agent or, with `forgetAgent`, removes it | `internal/store`, `internal/ng` |
| Send an agent a message from the hub itself | `tell` with `ng.HubNote` | `internal/store` |
| Know the hub role of an agent's kind: an orchestrator's, or a worker's for every other kind | `ng.RoleOf` | `internal/ng` |
| Keep only the hash of an agent's hub token outside its container, carry it in a label, a hub command or the JSON of `ng hub agents`, and read it back | `ng.TokenHash`, `ng.HashToken`, `ng.ParseTokenHash`, and `ng.HubAgent` for the JSON | `internal/ng` |
| Name the hub among a harness's MCP servers, the variables its config names for the address and the token, and how long it waits for one hub tool | `ng.HubServer`, `ng.HubEnv`, `ng.HubTokenEnv`, `ng.MostHubCall`, for an agent `ng.Agent.HasHubToken` says has a token | `internal/ng` |
| Lay out a hub's network: Docker's gateway, the hub's fixed address and port, and the agents' range | `ng.LayOutHubNetwork`, `ng.HubNetwork`, `ng.HubPort` | `internal/ng` |
| Plan which agents a hub knows: those made to reach it join, every other leaves, only a hub running this ng's image is changed, and a removal revokes its own token | `ng.HubMembers.Plan`, `ng.Hub.HubMembersOf`, `ng.HubMembers.JoinedLate` for one told of while it runs, `ng.Hub.Joinable`, `ng.Hub.Unjoinable` for why not, `ng.Agent.Reaches`, planned by `ng.PlanStart` as `ng.SyncHub` and by `ng.PlanRemove` as `ng.RevokeHubToken` | `internal/ng` |
| Serve a hub tool only to the roles that may see and call it, with every call audited before it runs and its answer after | `tool`, listed in `Hub.tools`, and `Hub.audit`, over `store.Store`: `Record`, `RecordAnswer` | `internal/hub`, `internal/store` |
| Know whether an agent may reach another through the hub: its orchestrator and that orchestrator's other workers, or an orchestrator's own workers; checked as a message or an answer is kept, so none slips past a move | `ng.TeamPlace.Reaches`, with `placesOf` in `store.Store`: `Send`, `AnswerQuestion` | `internal/ng`, `internal/store` |
| List who an agent may reach through the hub | `message.Siblings` | `internal/message` |
| Decide which agents to wake for the messages the hub holds, unread ones and those not closed in time, and say whether one in a state may be typed to and the one line ng types | `ng.PlanWakes` with `ng.WakeSnapshot`, `ng.PendingMessages`, `ng.UnclosedMessage`, `ng.WakeFor` and `ng.Woken`, `ng.AgentState.Wakeable`, `ng.WakeSnapshot.StillDue` for a wake under way, `ng.WakeLine` | `internal/ng` |
| Decide which messages were not closed in time, chased or not, and word what their sender and the orchestrator are told | `ng.PlanReports` with `ng.ChaseSnapshot` and `ng.Standing`, `ng.Report.Text`, `ng.ReportTeam.Notes` for who is told what, `ng.HubSender` | `internal/ng` |
| Note how each receiver of an open message stands over time, to add up how long it was stopped, blocked, not known or seen at all, and keep that between runs of `ng run` | `ng.WatchReceivers`, `ng.Sighting`, `config.State`: `Sightings`, `SaveSightings` | `internal/ng`, `internal/config` |
| Tell which orchestrator has an agent, by its token | `ng.Agent.OwnerIn` | `internal/ng` |
| Tell a message's sender and the orchestrator, once, from the hub itself, that it was not closed | `store.Store.ReportMessage`, through the hidden `ng hub report`, run by `docker.CLI` | `internal/store`, `internal/cli`, `internal/docker` |
| Wake one agent: set its draft aside, paste the line and send it in one step where `ng.Agent.CanSetAside` allows it, otherwise type the line, look again, then enter, or take the line back, and say what holds it | `agent.Wake`, with `ng.HoldReason`, `ng.Agent.StashKey` and `ng.Harness.StashKey` | `internal/agent`, `internal/ng` |
| Type to a harness only while its terminal stands as ng last saw it, in one exec, several keys as one command of tmux's | `docker.CLI`: `Pane`, `Press`, `LeaveHistory`, with `ng.Pane`, whose `Idle` says when someone last pressed a key, and `ng.Keys` | `internal/docker`, `internal/ng` |
| Read what a harness's prompt holds from its styled screen, tell text the user typed from the hint an empty one shows, and say whether the harness's stash is free for it | `ng.Harness.Prompt`, `ng.Prompt`, `ng.Prompt.StashFree`, `ng.ReadStyled`, asked for with `ng.ScreenLook` | `internal/ng`, each harness |
| Read and write a file that each hub's runner keeps of its own | `readOfHub`, `State.saveOfHub` | `internal/config` |
| Hear of every agent with messages it has not read, of every message neither closed nor reported, of every open request and of whose each worker is, through one process held open, and record a wake | `ng.HubWork`, `store.Store`: `WatchWork`, `MarkWoken`, through the hidden `ng hub watch` and `woken`, read by `docker.CLI`: `WatchWork`, `MarkWoken` | `internal/ng`, `internal/store`, `internal/docker`, `internal/cli` |
| Know on the Mac whose each worker is, as the hub says, find each of an orchestrator's workers among the agents by its token, and count how many are working, blocked and done | `ng.HubWork.Workers` with `ng.HubWorker`, `ng.TeamOf` with `ng.TeamWorker`, `ng.CountTeam` with `ng.TeamCount.Words`, heard by `ng run` and, for the screen, by `agent.Watch` through `agent.Teams` as `agent.WatchUpdate.Workers` | `internal/ng`, `internal/agent` |
| Ask for a worker to be started, stopped, restarted, removed or read, or for the children of the caller's own ticket, and wait for the answer as long as a harness waits for a tool | `request.Ask`, over `store.Store`: `AddRequest`, `Request`, `HearAnswer`, `Starting`, `WithdrawRequest` | `internal/request`, `internal/store` |
| Hold an orchestrator's request, a start's choices and ng's answer, check each as if a stranger typed it, and read a start from one | `ng.HubRequest` with `Check` and `StartRequest`, `ng.StartDetails.Check`, `ng.RequestAnswer` with `Encode` and `ng.ParseRequestAnswer`, `ng.IsRequestKey`, and `ng.LinkAnswer` and `ng.EncodeRun` with `ng.ParseRun` for what the hidden commands pass | `internal/ng` |
| Tell a request that only reads, which waits for no other and has a limit of its own, and one about the orchestrator that asks and not a worker of its | `ng.RequestAction`: `Reads`, `MostOpen`, `AboutAsker`, begun with `beginOwn` | `internal/ng`, `internal/agent` |
| Cut what a read found to one answer: a page of a log newest first, from where the last page ended however the log grew, a worker's changes, or an orchestrator's workers | `ng.LogRead.Page` with `ng.LogDetails` and `ng.LogPage`, `ng.ChangesOf` with `ng.WorkerChanges`, `ng.TeamShown` with `ng.WorkerShown`, each cut by its `short` in `ng.RequestAnswer.Encode` | `internal/ng` |
| Cut a value until it takes at most a number of bytes as JSON, or text to a number of bytes without splitting a character | `fitted`, `ng.CutBytes` | `internal/ng` |
| Carry out an orchestrator's request to read, and keep what Docker said of a failure in this Mac's log, telling the orchestrator nothing of the Mac and no command only the user has | `Runner.read`, and `tell` with `ng.ReadProblem` | `internal/runner`, `internal/ng` |
| Read how each of an orchestrator's workers is doing, and how many more may start | `agent.Workers`, with `List.read` for what each agent is doing and `ng.RunningWorkers.Room` | `internal/agent`, `internal/ng` |
| Have an orchestrator's request wait for the user's yes: hold one that would do something once nothing else refuses it, say what it would do, and refuse it after the yes when that changed | `approve` with `ErrWaitsForUser`, called by `Start`, `Stop` and `Remove`, for a start only when `ng.StartPlan.NeedsYes`, over `ng.ApprovalDetails` from `ng.StartPlan.Shown` and `ng.ShownEnd`, `ng.RequestStanding.ChangedSinceYes` and `ng.UserAnswersWithin`, kept with `store.Store`: `TakeRequest` with its `needsYes`, `ShowRequest` | `internal/agent`, `internal/ng`, `internal/store` |
| List the requests that wait for the user, pick one by its ID, word what they read, leave out one they can no longer answer, and keep their yes or no, for the user alone | `agent.Decide` with `ng.Approval`, `ng.Approval.Answerable`, `ng.ApprovalsOf`, `ng.PickApproval` and `ng.Approval.Warning`, `store.Store`: `Approvals`, `DecideRequest`, through the hidden `ng hub request waiting` and `decide`, run by `docker.CLI`: `HubApprovals`, `DecideRequest`, and heard by the screen in `ng.HubWork.Approvals` | `internal/agent`, `internal/ng`, `internal/store`, `internal/docker`, `internal/cli` |
| Tell an orchestrator, once, what came of a request the user was asked about | `tellClosed` with `ng.HubRequest.Closed` | `internal/store`, `internal/ng` |
| Mark what is read of a worker as its output and not instructions, or the titles of tickets as the words of whoever wrote them | `workerNotice`, `childrenNotice` | `internal/hub` |
| Know the ticket of the orchestrator that asks, from its container and never from what it says, and read what is under that ticket from its tracker | `ng.HubRequest.OwnTicket`, `agent.Children` | `internal/ng`, `internal/agent` |
| Say what each ticket under an orchestrator's waits for, cut to one answer | `ng.ChildrenOf` with `ng.ChildrenShown`, cut by its `short` in `ng.RequestAnswer.Encode` | `internal/ng` |
| Decide whether a request may be carried out on the agent found: who asked still stands, the worker is its own, and the agent did not run again since it was first begun | `ng.RequestStanding` with `Refused`, used by `ng.PlanStart`, and `refusedEnd` on it, used by `ng.PlanRequestedStop` and `ng.PlanRequestedRemove`, read by `begin`, under the worker's lock for all but a read | `internal/ng`, `internal/agent` |
| Take a request in the hub's store, record that it is begun, give its worker to who asked, and keep its one answer | `store.Store`: `TakeRequest`, `BeginRequest`, `LinkWorker`, `AnswerRequest`, through the hidden `ng hub request` commands, built with `requestStep`, run by `docker.CLI` | `internal/store`, `internal/cli`, `internal/docker` |
| Carry out each open request once, in order for each worker but for a read, which runs beside them, and answer it, through the hub and `ng run` stopping and coming back | `job` with `loop.carryOut` and `loop.step` | `internal/runner` |
| Give a requested worker its first instruction after its kind's prompt; know whether an agent is given its work as it starts, and give one that is the line its harness begins with | `ng.WithInstruction`, `ng.StartRequest.HasWork`, `ng.Opening`, `ng.LaunchInput.Opening` | `internal/ng`, each harness |
| Say whether a message wakes an agent, and what keeps one from it with the fix, for `ng ls` and the screen | `ng.ReportWaking`, `ng.WakingReport`, read by `agent.Waking` | `internal/ng`, `internal/agent` |
| Keep which agents `ng run` holds a wake of, in a file only it writes | `ng.WakeHold`, `config.State`: `WakeHolds`, `SaveWakeHolds` | `internal/ng`, `internal/config` |
| Refuse the text of a message or an answer that holds nothing or that the hub would not keep | `ng.CheckHubText`, with `ng.ErrEmptyText` and `ng.ErrTextTooLong` | `internal/ng` |
| Keep a message, a question or an answer, list a recipient's oldest open ones that fit in one look, and close each only for its recipient: a question by its one answer, anything else by its acknowledgement | `ng.HubMessage` with `ng.HubMessageKind`, `ng.FitsInbox` with `ng.HubMessage.InboxSize`, `store.Store`: `Send`, `OpenQuestion`, `AnswerQuestion`, `OpenMessages`, `Ack`, over the view `open_messages` | `internal/ng`, `internal/store` |
| Give a hub tool's caller a refusal in its one fixed sentence, whatever wrapped it, and log any other failure | `Hub.refusal`, which every tool calls | `internal/hub` |
| Make the hub with every tool's use case built over one store | `hub.New`, with `hub.Data` | `internal/hub` |
| List what Docker holds, parsed from `--format '{{json .}}'` | `list` | `internal/docker` |
| Say what ng-base is built from | `docker.BaseImage` | `internal/docker` |
| Say what the hub's image is built from: ng's own source, compiled in a build stage | `docker.HubImage`, with `source.Files` | `internal/docker`, root package |
| Name this ng's hub: a release's shared one or a build's own, its store, image and labels | `ng.HubFor`, `ng.Hub`, with `ng.HubLine` | `internal/ng` |
| Read the hub from what Docker lists, plan its bring-up and stop, say how it stands with the fix, and list the hubs other builds left | `ng.Hub.Found`, `ng.PlanHub`, `ng.PlanHubStop`, `ng.Hub.Report`, `ng.HubReport`, `ng.Hub.Others`, `ng.Hub.Stopped` | `internal/ng` |
| Bring the hub up under its lock, or stop it, for a start and `ng hub stop`, make its network, have it know the agents made to reach it and forget the rest, or forget one removed agent's token, and warn when it cannot be told | `agent.Hubs`: `down`, `ensure`, `apply`, `network`, `onNetwork` to make something on the network under the hub's lock, `address`, `members`, `sync`, `revoke`, with `warnUnless` | `internal/agent` |
| Ask the hub whether it and its store answer, for its health check | `hub.Ping` | `internal/hub` |
| Name an image by a hash of its files and build arguments | `ng.Image.Tag` and `ng.Image.Hash`, with `ng.ImageFile` | `internal/ng` |
| Check a kind's `Dockerfile` starts `ARG BASE` then `FROM ${BASE}`, and build its image on ng-base from the `Dockerfile`'s folder | `ng.KindImage` | `internal/ng` |
| Know whether an image is built, build it, and remove older ones of its repository no container uses | `docker.CLI`: `ImageExists`, `BuildImage`, `RemoveOlderImages`, `RemoveImage` | `internal/docker` |
| Say why a process failed, in its own words | `command.Result.Complaint`, or `Explain` to keep the error | `internal/command` |
| Hold a secret | `ng.Secret` | `internal/ng` |
| Name every variable an agent gets a secret in: the git token and each login of its harnesses, and replace those secrets in text from inside it with `[redacted]`, whole or any 12 characters of one in a row, its control characters dropped, in a turn or a diff too | `ng.SecretEnv`, `ng.Redact`, `ng.Turn.Redacted`, `ng.RepoDiff.Redacted` | `internal/ng` |
| Report a problem with its fix | `ng.Diagnostic` | `internal/ng` |
| Know whether a run's diagnostics stopped it, and which one did | `ng.Stopped`, `ng.StoppedBy` | `internal/ng` |
| Drop a password or token from a git address | `ng.WithoutCredentials` | `internal/ng` |
| Refuse a git address that reads as an option or holds a password or token | `ng.CheckAddress` | `internal/ng` |
| Name a repo by its host and path, place its mirror, and say the https address an agent fetches it at | `ng.ParseRepo` (which records `ng.Repo.Site`), `ng.Repo.Mirror`, `ng.Repo.Host`, `ng.Repo.Path`, `ng.Repo.Remote` | `internal/ng` |
| Know whether two addresses are one repo, order repos by name, or find one in a list | `ng.SameRepo`, `ng.Repo.Is`, `ng.Repo.Compare`, `ng.FindRepo` | `internal/ng` |
| Say where a repo's mirror stands, in ng's words, refuse one that cannot be read from, and plan a repo's add | `ng.FoundMirror`, `ng.RepoFound.State`, `ng.MirrorState.Words`, `ng.RepoFound.Unready`, `ng.PlanRepoAdd` | `internal/ng` |
| Say a directory holds something other than the clone or mirror wanted | `ng.NotACopy`, `ng.Copy` | `internal/ng` |
| Clone a repo, or mirror it, and say where a clone, a worktree or a mirror came from | `git.CLI`: `Clone`, `Mirror`, `Origin`, `CheckoutOrigin` for a worktree too, `MirrorOrigin` | `internal/git` |
| Read the name and email of this Mac's global git config, put the `[git]` table of `config.toml` before it, refuse a value that is not one line of text, name their keys, and show them as git does | `git.CLI.Identity`, `ng.GitIdentity`, merged in `ng.PlanStart`, `ng.IsGitIdentityText`, `ng.GitNameKey`, `ng.GitEmailKey` | `internal/git`, `internal/ng` |
| Read the files pathspecs match on a mirror's default branch, in a fixed number of git runs, naming each link and each file too large it did not read, and match a path alone | `git.CLI.ReadFiles`, `ng.FilesRead` with `Unread` for why, `ng.RepoFile`, `ng.MostRepoFile`, `ng.FileTooLarge`, `ng.NotAFile`, `ng.LiteralPathspec` | `internal/git`, `internal/ng` |
| Read every file of a kind's folder, of any size, for its image to be built from, refusing a link | `git.CLI.ReadFolder` on a mirror, `config.Files.KindFolder` on this Mac, with `ng.NotAFile` | `internal/git`, `internal/config`, `internal/ng` |
| Know a tracker's folder or settings file by its name and place, and name the file to the user | `ng.IsTrackerName`, `ng.TrackerOf`, `ng.TrackerFile.Where` | `internal/ng` |
| Read the tracker files, from a repo's files or on this Mac, each with its prefix | `config.Files`: `RepoTrackerFiles`, `TrackerFiles`, with `ng.TrackerFilesIn` and `ng.CheckPrefix` | `internal/config`, `internal/ng` |
| Decide which file defines each prefix, and which prefixes two files define | `ng.IndexTrackers`, `ng.TrackerIndex` | `internal/ng` |
| Read a ticket, decide whether a target is a ticket and on which tracker, and check what a tracker's script says of it | `ng.ParseTicket`, `ng.TrackerIndex.TicketOf`, `ng.ParseTicketReply`, and `ng.ParseChildrenReply` for what `children` says is under a ticket | `internal/ng` |
| Read what a script printed as one JSON object, refusing a key ng does not know | `decodeReply` | `internal/ng` |
| Read a service's name from where its `service.toml` sits, or split the path of any file in its folder, refuse a name, image or ports ng cannot use, and read the file strictly | `ng.ServiceOf`, `serviceFileOf`, `ng.Service.Check`, `config.Files.Service` | `internal/ng`, `internal/config` |
| Find each service's folder among the .ng files `macfile.Files.NgFiles` read, read each copy for a start or a check, refusing one with no ng-service or one over `ng.MostServiceScript`, group the copies a start runs as one, and say why a start refuses them | `serviceFoldersIn`, `ng.ServiceReads`, `ng.ServiceRead`, `serviceCopies` with `ng.ServiceCopy.Same`, `serviceCopy.refusal` | `internal/ng` |
| Check the checkouts below a folder: a line for each service of each repo and each tracker prefix, and a warning for each place not read | `ng.CheckCheckouts`, with `ng.CheckoutSnapshot`, `ng.CheckoutChecked` and `ng.CheckoutFiles` | `internal/ng` |
| Pick the one copy of a service its copies describe, for a start, or refuse them in the words ng check fails it with, and list the names copies define | `ng.ServiceCopy`, `ng.PickServiceCopy`, `ng.ServiceNames`, `Services.pick`, with `ng.CheckServiceName` for a name alone | `internal/ng`, `internal/service` |
| Name and label the container and volumes of one repo's service, read the service back from its container's labels, refuse a container name another service has, find the agents that use it, and plan its start and stop | `ng.Service.Container`, `ng.Service.Volume`, `ng.Service.Labels`, `ng.Service.VolumeLabels`, `ng.ServiceFromLabels`, `ng.Service.NameTaken`, `ng.ServiceSelector` for every repo's service of a name, `ng.Service.UsersSelector`, `ng.PlanServiceStart`, `ng.PlanServiceStop`, `ng.ServiceSpec` | `internal/ng` |
| Know which repo a service command means: the folder's, or the one `--repo` names among those with a checkout here or those with a container of the service, or refuse, listing the repos running it | `Services.pick` with `Services.folderRepo` and `Services.namedRepo`, over `ng.PickCheckoutRepo`, `ng.PickRunningRepo` and `ng.OutsideServiceRepo` | `internal/service`, `internal/ng` |
| Group the copies of services, and the places not read that may hide one, by the repo their checkouts were cloned from, for a start and a check | `ng.ServicesByRepo`, `ng.RepoServices`, `ng.ServicesOf` | `internal/ng` |
| Read the repo a checkout's origin names, without its credentials, know whether a checkout needs it, and warn when git could not tell | `ng.OriginRepo`, `ng.CheckoutChecked`: `NeedsOrigin`, `Placed`, `Unplaced` | `internal/ng` |
| Find the top of the checkout a folder is in | `macfile.Files.CheckoutTop`, or `ng.CheckoutFiles.Top` for one `NgFiles` read | `internal/macfile`, `internal/ng` |
| Hash parts of a name or a label to a number of hex digits | `hashOf` | `internal/ng` |
| Start, stop and restart a service: ask, lock, find, plan, apply, and wait for it to say ready | `service.Services`, with `Services.run`, `confirmStop`, `planStart`, `apply` and `waitForReady` | `internal/service` |
| Say another ng holds the lock of an agent or a service | `ng.HeldElsewhere` | `internal/ng` |
| Know whether Docker holds an image, by tag or digest, written with or without docker.io | `exists`, with `splitImage` | `internal/docker` |
| Pull a service's stock image and read the folders it keeps its data in, and make, find, start and ask a service's container | `docker.CLI`: `ImageVolumes`, `CreateServiceVolume`, `FindService`, `ServiceContainers` for every repo's of a name, `CreateServiceContainer`, `StartContainer`, `CopyScript`, `ServiceReady`, `ServiceUsers` | `internal/docker` |
| Read what a service's `add-agent` printed, its secrets held apart, check an app's `[services.<name>]` tables, and name each value by the variable the app maps it to | `ng.ParseServiceReply`, `ng.ServiceValues`, `ng.ServiceMappings.Check`, `ng.ServiceMappings.Env`, `ng.ServiceEnv` | `internal/ng` |
| Read every `app.toml` of a repo strictly, leaving out dependencies' folders, refuse each one ng cannot use and each variable two apps clash on, and list the services the repo's apps use | `ng.ReadApps`, `ng.RepoApps`, `ng.App`, `ng.AppPathspec`, `config.Files.AppServices`, `Start.checkApps` | `internal/ng`, `internal/config`, `internal/agent` |
| Know whether an agent was started on a ticket, and which, whether it clones a repo, and the repos it clones | `ng.Agent.Ticket`, `ng.Agent.HasRepo`, `ng.Agent.Repos` | `internal/ng` |
| Know the one repo an agent's harness starts in, if any, and where each of its clones and their mirrors are in its container | `ng.Agent.MainRepo`, `ng.Agent.Dir`, `ng.Agent.Clones` | `internal/ng` |
| Pick repos among those listed by what the user calls them, or all, or none, or leave them to what `default_repos` picks | `ng.RepoChoice` with `ng.RepoPick`, `ng.StartSettings.RepoDefaults` | `internal/ng` |
| Find the repo a name calls among a set of an agent's own repos first, those it clones or those picked for it, then those listed | `findOwn` | `internal/ng` |
| Look at a repo's mirror and fetch it before a start reads or clones from it | `Mirrors.freshen`, or `Mirrors.freshenAll` for several | `internal/agent` |
| Say on the bottom bar how a run the user asked for from a list ended | `outcome` | `internal/screen` |
| Group and order the screen's workers by repo | `groupOf` | `internal/screen` |
| Name a list panel and the key that jumps to it, which numbers it in its title | `pane.name`, `pane.key` | `internal/screen` |
| Say how many lines of a list are out of view | `outOfView` | `internal/screen` |
| Lay out the lists and the session's panel at the sizes the user dragged them to, kept within the least sizes, for drawing and for clicks, and say what a click at a cell lands on: a panel, and the row there | `model.middle`, `model.listsArea`, `model.listsWidth`, `model.sessionPanel` and `model.sessionArea` built on it, `model.listPanels` with `listPanel.inside`, `block.top` and the wheel's `model.scroll`, `clampSize` with `model.fitListsWidth`, `model.listHeights` and `fitListHeight`, and `model.spotAt` | `internal/screen` |
| Know which border a cell is on, and resize the panels by dragging it, saving the sizes one save at a time | `model.borderAt`, `border`, `dragging`, `model.dropDrag` for a drag whose release never came, `model.drawSession` to draw a session cut to its panel while dragging, `layouts`, `model.saveLayout`, `border.heights` for which panel a border across resizes, `layouts.height` for its picked height, and `Screen.saveUnsaved` for sizes the screen ended before saving | `internal/screen` |
| Keep the sizes of the screen's panels between runs, in a file only ng writes, reading one it cannot use as no sizes | `ng.ScreenLayout`, `config.State`: `ScreenLayout`, `SaveScreenLayout`, through `setup.ReadLayout` and `setup.SaveLayout` | `internal/ng`, `internal/config`, `internal/setup` |
| Draw a line of the new-agent form, and its picked choice: alone, or among every choice that fits | `theme.fieldRow`, `model.picked`, `model.pickedAmong`, with `theme.unpicked` for the choices beside it | `internal/screen` |
| Run a tracker's script, handing it its settings file, or say it is not installed on this Mac, or outdated, and name the setup menu's choice that installs it | `tracker.Scripts`: `Get`, `Start`, `Children`, with `ng.ErrTrackerNotInstalled`, `ng.TrackerNotInstalled`, `ng.TrackerOutdated` and `ng.InstallTracker` | `internal/tracker`, `internal/ng` |
| Name a login's Keychain account | `ng.LoginAccount` | `internal/ng` |
| Find a harness's provider, or list them | `ng.FindProvider`, `ng.ProviderIDs` | `internal/ng` |
| Check a pasted token's shape | `ng.Provider.Check` | `internal/ng` |
| Decide what a harness menu offers | `ng.HarnessActions`, `ng.LogoutProviders` | `internal/ng` |
| Decide what setup does to a kind file, or to a repo's mirror | `ng.ShippedFile.Action`, `ng.RepoFound.Action` | `internal/ng` |
| Say how a file ng ships for the user to edit, or shipped once and ships no more, stands on this Mac, a kind file or a tracker's, and what ng does to it | `ng.ShippedFile`, `ng.ShippedFile.Gone`, `ng.ShippedState`, `ng.ShippedAction` | `internal/ng` |
| Read and write one folder of the files ng ships for the user to edit, keeping what the user edited and removing an unedited copy of one it ships no more | `config.Shipped`: `Find`, `Apply`, from `config.Files.Kinds` or `config.Files.Trackers` | `internal/config` |
| Group the trackers ng ships, find one by its name, say how each stands on this Mac, and where its settings go | `ng.TrackerSeeds`, `ng.FindSeed`, `ng.TrackerSeed.State`, `ng.SeedState.Installed`, `ng.TrackerSeed.SettingsWhere` | `internal/ng` |
| Say how a harness is installed and run in an agent: its commands, its environment, its files, and each login's variable | `ng.Harness.Install`, `ng.Harness.Launch`, `ng.Provider.Env` | `internal/ng` |
| Say where a harness saves its conversation, what of it to copy, how to read it, the command that reads it within a size, and how what it printed becomes turns; keep its folder there from the agent's start; and turn turns into what a log shows, each with an ID that stays its own while the conversation grows | `ng.Harness.Conversation`, `ng.Conversation` with `Command` and `Parse`, `ng.ConversationMark`, `ng.LogEntries` | `internal/ng` |
| Say how to read an agent as its container stands, name and label a reader of it, know a reader another ng left, and say an image lacks what a read needs | `ng.ReadRouteOf`, `ng.Agent.ReaderContainer`, `ng.Agent.ReaderLabels`, `ng.ReaderStale`, `ng.Agent.CannotRead` | `internal/ng` |
| Read what a clone has checked out, a branch or a commit, by copying one file out of its container | `docker.CLI.CloneHead`, `ng.HeadFile`, `ng.ParseHead`, `ng.CloneHead` | `internal/docker`, `internal/ng` |
| Read what a clone holds that its remote's default branch does not, in one run of git's read-only commands, each part cut at a size, and the names of its untracked files, and know whether a copy cut short still holds its history | `ng.DiffRead`, `ng.ParseDiff`, `ng.RepoDiff`, `ng.CloneList`, `ng.HistoryCopied`, with `cloneRead` for what every read of a clone starts with | `internal/ng` |
| Read what removing an agent throws away for good, in one run of git's read-only commands, give it an ID that changes with it, and list it for the user or in an answer | `ng.LostRead`, `ng.ParseLost`, `ng.RepoLost`, `ng.LostOf`, `ng.Lost`, read by `Reading.lost` | `internal/ng`, `internal/agent` |
| Decide whether an orchestrator's removal may go on: its own worker, and nothing lost but what it says to discard | `ng.PlanRequestedRemove`, with `ng.RemoveAsked`, `ng.RemovePlan` and `ng.RemoveDetails` | `internal/ng` |
| Hold what the settings file says of one harness, and run it once with its env | `ng.HarnessSettings`, `ng.HarnessRun` | `internal/ng` |
| Know whether a name can name an environment variable, and whether text can be an argument or a variable's value | `ng.IsEnvName`, `ng.HasNUL` | `internal/ng` |
| Write a harness's JSON config into an agent's home | `ng.JSONFile` | `internal/ng` |
| Write the hook or plugin that makes a harness say it is ready | `ng.ReadyFile` | `internal/ng` |
| Name an agent's home and a path in it, its working folder, its status file and the file that says its tracker was told, and read them as one | `ng.AgentHome`, `ng.InHome`, `ng.Agent.Dir`, `ng.StatusFile`, `ng.TicketStartedFile`, `ng.AgentStatus` | `internal/ng` |
| List the IDs of harnesses | `ng.HarnessIDs` | `internal/ng` |
| Say whether a harness is logged in, or why ng could not tell | `ng.LoggedIn`, `ng.Unchecked` | `internal/ng` |
| Say whether a stored login is missing, stored or malformed, and what an agent made now could not use of a harness's logins | `ng.JudgeLogin`, `ng.Agent.LoginProblems` | `internal/ng` |
| Pick a new agent's kind from its ticket's direct children, and say why; refuse a name with no kind; say why the children could not be read, with how to name the kind or mend the script | `ng.PickKind`, `ng.KindPick` with `ng.KindPick.WithArticle`, `ng.TrackerIndex.TicketToPick`, `ng.NeedsKind`, `ng.ChildrenUnread`, read in a start with `ng.StartPlan.ReadChildren`, and for the screen's form with `agent.PickKind` | `internal/ng`, `internal/agent` |
| Know a worker or an orchestrator from an agent of any other kind, and list the kinds a new agent may be, the worker first | `ng.WorkerKind`, `ng.OrchestratorKind`, `ng.KindChoices` | `internal/ng` |
| Check an agent's target or kind before it becomes a name or a path | `ng.IsAgentTarget`, `ng.IsAgentKind`, and `ng.CheckTarget` for the diagnostic | `internal/ng` |
| Name an agent's container, or label it | `ng.Agent.Container`, `ng.Agent.Labels` | `internal/ng` |
| Read an agent back from its container's labels | `ng.AgentFromLabels` | `internal/ng` |
| Read an agent and how it is doing from its container, as Docker describes it, then what its harness signals or why ng could not read it | `ng.AgentContainer.Listed`, `ng.ListedAgent.Doing`, `ng.ListedAgent.NotRead` | `internal/ng` |
| Know what a running agent is doing, and what a blocked one needs someone for | `ng.Activity`, read by `ng.ParseActivity` from `ng.ActivityFile` | `internal/ng` |
| Read the status a harness signals, and save it | `scanner`, `parseReport`, `watch`, `activity.after`, `file.save`, `file.forget` | `internal/docker/image/activity` |
| Find an agent's container by its labels | `ng.AgentSelector` | `internal/ng` |
| Say why no one can attach to an agent as it stands, with the fix | `ng.Agent.AttachRefused` | `internal/ng` |
| Say whether Docker is there and answers, with the fix, from a probe with a time limit | `ng.CheckDocker`, `ng.ProbeOf` | `internal/ng` |
| Show every agent again whenever one changes, through Docker stopping and coming back | `agent.Watch`, with how the hub and `ng run` stand in `agent.WatchUpdate.Waking` | `internal/agent` |
| Read the end of an agent's session without attaching, within a time limit, its tokens redacted, joining the lines tmux wrapped when asked | `agent.LastLines`, and `lastLines` with `screenRead` inside the package, over `docker.CLI.Screen` | `internal/agent` |
| Be told that a container or an agent's status changed | `docker.CLI`: `WatchAgents`, `WatchActivity` | `internal/docker` |
| Say how far a harness got, from its status, whether it came up before, and whether it runs | `ng.HarnessStateOf` | `internal/ng` |
| Refuse a name a use case cannot take, listing the ones it can and where ng looked | `ng.NameError` | `internal/ng` |
| Write text as one word a shell reads back, such as a path in a fix | `ng.ShellWord` | `internal/ng` |
| Read a release's version, refuse a build that is no release, decide whether to update, check a download's checksum and the version it says, and say what `ng version` prints | `ng.ParseVersion`, `ng.Version`, `ng.RunningRelease`, `ng.PlanUpdate`, `ng.CheckDownload`, `ng.CheckVersionSaid`, `ng.VersionLine`, with `ng.ReleaseBinary` and `ng.ReleaseChecksums` | `internal/ng` |
| Know whether a release newer than the ng that runs is out, for `ng update` and the screen | `setup.CheckUpdate` | `internal/setup` |
| Find the newest release of ng and download its files, over HTTPS with no token | `release.GitHub`: `Latest`, `Download` | `internal/release` |
| Find the file of the ng that runs, stage a program beside it, run its `version`, and move it over in one step | `install.Binary`: `Path`, `Stage`, `Version`, `Replace`, `Discard` | `internal/install` |
| Know whether the program of an ng that goes on running was replaced | `install.Binary.Running`, then `install.Running.Replaced`, which `ng run` ends on | `internal/install` |
| Find a program in the folders given or on PATH, without starting it | `command.Find` | `internal/command` |
| Name this ng's LaunchAgent, its file and its log: the releases' shared one or a build's own, by its program's path; say what setup does to it from what is found, and list the other builds' with the commands that remove them | `ng.LaunchAgentPlace`: `For`, `Others`, `Target`, with `ng.LaunchAgent`, `ng.LaunchAgentState`, `ng.LaunchAgentFound`, `ng.LaunchAgentSearchPath` | `internal/ng` |
| Look at a LaunchAgent and at the PATH its file holds, install, start or remove it, and list every ng's | `launchd.CLI`: `Find`, `SearchPath`, `Install`, `Start`, `Remove`, `Installed` | `internal/launchd` |
| Have launchd keep a hub's `ng run` going, and wait until it runs | `setup.KeepRunning` | `internal/setup` |
| Show text from inside a container without its control characters | `ng.Printable` | `internal/ng` |
| Keep text on one line, without control characters, and cut to a number of characters: a ticket's title, as an agent keeps and the screen draws it, a tool's input in a log, and a failure `ng run` logs | `ng.CutLine`, and `safeTitle` on it, held in `ng.Agent.TicketTitle` | `internal/ng` |
| Name an agent to the user | `ng.Agent.Named` | `internal/ng` |
| Say the command that starts, attaches to, stops or removes an agent, or that the next start tells its tracker | `ng.Agent.StartCommand`, `ng.Agent.SaysToStart` for a problem whose fix is that command, `ng.Agent.SaysToTellAgain` for one whose fix is that the next start tells the tracker, `ng.Agent.AttachCommand`, `ng.Agent.StopCommand`, `ng.Agent.RemoveCommand`, `ng.Agent.TellAgain` | `internal/ng` |
| Say the command that logs in to a harness, or logs gh in to a host, and refuse a start gh has no token for | `ng.LoginCommand`, `ng.GhLoginCommand`, `ng.NoGitToken` | `internal/ng` |
| Say to run ng setup when the settings file is missing | `ng.ConfigFile.Require` | `internal/ng` |
| Treat a docker command that failed because another ng got there first as done | `settled` | `internal/docker` |
| Run a command in an agent's container as the agent, with or without flags for exec | `asAgent`, `asAgentWith` | `internal/docker` |
| Put ng's labels on what Docker makes, or match only what carries them | `labelArgs`, `labelFilters` | `internal/docker` |
| Hand Docker files as an archive on standard input | `tarOf` | `internal/docker` |
| Read what every agent's start needs from the settings file, or the kinds on this Mac and built into ng | `config.Files.Agents`, `KindNames`, `KindFile`, `BuiltInKindFile`, `CheckKindSettings` | `internal/config` |
| Take one agent's lock, without waiting | `lock.Dir.Take` | `internal/lock` |
| Take the lock of one repo's service, by its container's name, waiting for it or not | `lock.Dir.TakeService`, which shares `Dir.wait` with `TakeMirror` | `internal/lock` |
| Hold one repo's mirror while fetching or making it, waiting for any other ng that holds it | `lock.Dir.TakeMirror`, taken by `Mirrors.fetch` in both packages and by setup's `Mirrors.mirror`, each through its package's `MirrorLocks` | `internal/lock`, `internal/agent`, `internal/setup` |
| Hold a LaunchAgent while installing, starting or removing it, waiting for any other ng that holds it | `lock.Dir.TakeLaunchAgent`, through `setup.KeepRunningLocks` and `agent.HubLocks` | `internal/lock`, `internal/setup`, `internal/agent` |
| Hold the hub while bringing it up or stopping it, waiting for any other ng that holds it | `lock.Dir.TakeHub`, through `agent.HubLocks` | `internal/lock`, `internal/agent` |
| Know whether a name stays in the folder it is put in, before it becomes a file's name | `ng.IsFileName` | `internal/ng` |
| Start a watch again each time it ends, and be told why it ended | `agent.KeepWatching` | `internal/agent` |
| Let one `ng run` run for each hub, and know whether one does | `lock.Dir`: `TakeRunner`, `RunnerRuns` | `internal/lock` |
| Keep orchestrators' starts to the limit on workers that run at once: hold each start, count the others held and the workers that run under one short lock for the whole Mac, and refuse one too many | `lock.Dir.ReserveWorker`, through `agent.Reservations`, with `ng.CountWorkers` and `ng.StartSettings.MaxWorkers`. `lock.Dir.StartsHeld` lists those held for a caller that only counts. `ng.WorkersUp` is the one rule of which workers count, which `agent.Watch` counts by too, for the `ng.WorkerCap` on the screen's top bar | `internal/lock`, `internal/agent`, `internal/ng` |
| Record on this Mac that the user stopped a worker, so its orchestrator may not start it until they agree, and forget it with a start that is accepted or a removal of the user's | `ng.UserStop`, `config.State`: `UserStop`, `SaveUserStop`, `ForgetUserStop`, through `agent.UserStops` | `internal/ng`, `internal/config`, `internal/agent` |
| Take an agent's lock in a use case, or say another ng holds it, and release it | `lockAgent`, `unlock` | `internal/agent` |
| Find an agent by its container, and know whether its labels are an agent's | `findAgent` | `internal/agent` |
| Find an agent by its container and labels, or say no agent has that name, listing the kinds, with how to start one of the kind wanted | `findLabelled`, `missing` | `internal/agent` |
| Read an agent without starting it: in itself when it runs, otherwise in a sealed reader removed once read, within a limit on size and time, for the user or for an orchestrator's request | `agent.Reading`, held by `Logs`, `Diff` and `Remove`, with `readTarget` and `toCopy`, `Reading.findFor` and `refuseReplaced` for a request, and `Reading.clone` for one repo; `ReaderCleanup` and `removeReaders` remove its readers, for a read and for `ng rm` | `internal/agent` |
| Run a read in an agent, make, run, list and remove a reader, copy a folder into one kept within a size and refusing a link that leaves it, and read the secrets and the image an agent was given | `docker.CLI`: `Read`, `CreateReader`, `RunReader`, `Readers`, `RemoveReader`, `CopyIn` with `keepWithin`, `GivenSecrets`, `ImageOf` | `internal/docker` |
| Make, boot, find and remove an agent's container, clone its repos, and work in it as the agent | `docker.CLI`: `CreateContainer`, `Boot`, `StartContainer`, `FindAgent`, `ListAgents`, `StopContainer`, `RemoveContainer`, `CloneRepo`, `WriteHome`, `StartHarness`, `HarnessRuns`, `AgentStatus`, `Activity`, `ClearStatus`, `MarkTicketStarted`, `SetGitIdentity`, `Screen`, `CheckLogin` | `internal/docker` |
| Show an agent's harness on a terminal, the user's or one the screen opened, with or without the wheel scrolling its history, in full colour where the terminal shows it | `docker.Terminal.Attach`, with `ng.BackToLive` to leave the history, `ng.ToHarnessCtrlB` for the key tmux keeps, and `ng.LeaveKey` for the key the screen keeps | `internal/docker`, `internal/ng` |
| Show an agent's live session on the screen, pass on what the user types to it without waiting on the agent, and keep it showing while the list has the keys | `sessions.open`, `liveSession` and its `outbox`, `ownBytes` for the keys the emulator sends wrongly, `model.browsing` with `model.toList`, and `cutShort` for what ending the screen kept from it | `internal/screen` |
| Hold what the user types to a live session while a copy for it runs, and send it after in order | `model.input`, `model.copiedIn`, `model.sendHeld` | `internal/screen` |
| Select a live session's text with the mouse; select a row, focus a panel, give the list or the session the keys, or do what enter does, with a click or a double-click; scroll with the wheel | `model.mouse`, `selection`, `liveSession.text`, `model.click`, `model.clickRow`, `model.wheel` | `internal/screen` |
| Run the screen's slow work where it never waits | `inBackground` in `Screen.Run` | `internal/screen` |
| Draw a box over the dimmed screen that takes every key while it is open: help, the new-agent form, the box that hands a worker over, the box of an orchestrator's requests that wait for the user, a use case's question and quitting's | `dialog`, `dialogKey`, `model.dialog`, `model.over`, `askMsg` with `asker.ask` for a question a use case waits on, each given as its `askDialog`, `theme.indented` for its plain lines, and `theme.problem` for why it cannot go on | `internal/screen` |
| Start, stop, remove and hand over an agent from the screen through the use case its command runs, show a start's steps on its row, and ask a use case's question | `controls`, `stepSender`, `asker`, `start`, and `leftBehind` for what a start, stop, removal or handover cancelled at quit left undone, worded by `ng.Agent.EndCancelled` and `ng.Agent.HandCancelled` | `internal/screen` |
| Show or copy a cell of a session only when it can be read | `readable` | `internal/screen` |
| Put an error on the one line of the bottom bar | `oneLine` | `internal/screen` |
| Draw what went wrong and its fix in the session panel | `model.explained` | `internal/screen` |
| Name an agent in a title, its target before its ticket's title so a cut leaves the target whole, and end a panel's title with words never cut, such as `attached` | `titled`, and `box.kept` | `internal/screen` |
| Mark text as a paste, or know one by its marks | `ng.AsPaste`, `ng.PasteStart`, `ng.PasteEnd` | `internal/ng` |
| Read a paste as files dropped on the terminal, name them in a new folder of the agent's home, and write their paths there to paste | `ng.DroppedPaths`, `ng.PlanDrop`, `ng.DropFolder`, `ng.PastedPaths` | `internal/ng` |
| Refuse a drop that is not a plain file of at most 100 MB, with the words from the one limit | `ng.DropTooLarge`, inside `ng.PlanDrop`, and `ng.MostDropped` | `internal/ng` |
| Know whether a character acts on a terminal rather than shows | `actsOnTerminal`, which `ng.Printable` builds on | `internal/ng` |
| Copy what a paste names, or the clipboard's picture, into an agent | `agent.Paste`, `agent.Screenshot`, with `findOnMac` and `dropIn` | `internal/agent` |
| Put a session's text on the clipboard unless it names files on this Mac | `agent.Copy` | `internal/agent` |
| Find a file on this Mac without following a link, and read a plain one of at most a size, opening no link | `macfile.Files`: `Find`, `Read` | `internal/macfile` |
| Read every file of every `.ng` below a folder, by the checkout it is in, following no link, leaving out the folders ng check and ng service skip, as ng start does for `app.toml`, and listing each place it could not read | `macfile.Files.NgFiles`, with `ng.SkipsFolder`, and `inSkippedFolder` for a file's path alone, `ng.UnderNg`, `ng.InNg`, `ng.CheckoutsFound` and `ng.MostNgFile` | `internal/macfile`, `internal/ng` |
| Read the picture on the Mac's clipboard, and put text on it | `clipboard.Mac`: `ReadPicture`, `SetText` | `internal/clipboard` |
| Know Docker's server architecture, find or make a network by name, which services do today with `ng`, find, make on a subnet Docker picks, read and remove a hub's network, and name every network ng made | `docker.CLI`: `ServerArch`, `NetworkExists`, `CreateNetwork`, `HubNetworkExists`, `CreateHubNetwork`, `HubNetwork`, `NetworkInUse`, `RemoveHubNetwork`, `Networks` | `internal/docker` |
| Run an `ng hub` command in the hub's container, on its store: list the agents it knows, make one known, or revoke one token | `askHub` with `inHub`, `docker.CLI`: `HubAgents`, `JoinHub`, `LeaveHub`, through the hidden `ng hub agents`, `join` and `leave`, `cli.OpenHubStore` and `cli.HubStore` | `internal/docker`, `internal/cli` |
| Make, find and remove the hub's sealed container and its store's volume, and read its log | `docker.CLI`: `CreateHub`, `FindHub`, `VolumeExists`, `CreateVolume`, `RemoveVolume`, `HubLogs`, with `sealed.create`, on the network it is given, shared with `CreateContainer` and `CreateReader`, all built on `ngCreate`, which `CreateServiceContainer` builds on too | `internal/docker` |
| Plan an agent's start, and pick its harness and model | `ng.PlanStart` | `internal/ng` |
| Pick a file of a kind, such as its prompt, for an agent: the kind's folders in its main repo, then the nearest of the app's, the root's, this Mac's and the one built into ng, and name it | `ng.Agent.KindDirs`, `ng.KindFilesFound.Nearest`, `ng.KindFile`, `ng.KindFile.Where`, `ng.KindLevel` | `internal/ng` |
| Know whether an agent's kind exists, or refuse it naming every place ng looked | `ng.Agent.CheckKind` | `internal/ng` |
| List the files ng reads in a kind's folder | `ng.KindFileNames` | `internal/ng` |
| Name a file in a repo to the user | `ng.Repo.FileWhere` | `internal/ng` |
| Split a repo path at a folder of an app's `.ng`, into the app's folder and the path inside | `inNgFolder` | `internal/ng` |
| Fill the placeholders of a kind's prompt, for an agent on a ticket or on a name | `ng.Agent.Prompt` | `internal/ng` |
| Fill a Go template, failing on a placeholder its data lacks | `fill` | `internal/ng` |
| Prove a provider takes an agent's login, and pick which logins a start checks | `ng.LoginCheck`, `ng.BearerCheck`, `ng.CheckedLogins`, `ng.Agent.LoginProblem`, `ng.CheckFailed` | `internal/ng` |
| Plan an agent's stop or removal | `ng.PlanStop`, `ng.PlanUserStop` for one of the user's, `ng.PlanRemove` | `internal/ng` |
| Warn of what removing an agent loses, or of the agents a service's stop cuts off, then ask, in one wording wherever it is asked | `ng.Warning`, from `ng.Agent.RemoveWarning` and `ng.Service.StopWarning`, shown by `terminalAsker.confirmWarning` | `internal/ng`, `internal/cli` |
| Name each step of an agent's or a service's start for the user, find the step of an action, and print the steps as they run | `ng.Step`, `ng.Steps`, from `ng.StartPlan.Steps` and `ng.ServicePlan.Steps`, both grouped by `stepsOf`, `ng.Steps.Of`, `ng.Step.Ends`, `stepPrinter` built by `newStepPrinter` | `internal/ng`, `internal/cli` |
| Know which harnesses a new agent may run on, the default first | `ng.StartSettings.HarnessChoices`, read with the kinds by `agent.Choices` | `internal/ng`, `internal/agent` |
| Stop or remove an agent: lock, find, plan, confirm, apply | `ending`, `EndResult` | `internal/agent` |
| Say a run needed an answer and had no one to ask | `ng.ErrNoOneToAsk` | `internal/ng` |
| What a harness use case works on: settings file, Keychain, harnesses | `Machine`, with the `Config` and `Keychain` interfaces | `internal/setup` |
| Read and write the files of the agent kinds, or of the trackers ng ships | the `Shipped` interface | `internal/setup` |
| Read the config file a command needs | `readConfig` | `internal/setup` |
| What a repo use case works on: settings file, git, the mirrors' directory, the mirrors' locks | `Repos`, with the `RepoConfig` interface, and `Mirrors`, with the `Git` and `MirrorLocks` interfaces, which setup uses alone | `internal/setup` |
| Look at the mirror of one repo, or of every listed repo | `Mirrors.findMirror`, `Mirrors.findRepos` | `internal/setup` |
| Know which harnesses are added, or find an added one | `readAdded`, `added` | `internal/setup` |
| Find a harness ng supports by its ID | `ng.FindHarness` | `internal/ng` |
| Refuse a name that is not an added harness | `notAdded` | `internal/setup` |
| Look up which of a harness's logins are stored | `findLogins` | `internal/setup` |
| Pick a provider: the one given, the only one, or ask | `pickProvider`, `ProviderQuestion` | `internal/setup` |
| Refuse a pick that was not offered | `offered` | `internal/setup` |
| Ask for a token and store it | `login` | `internal/setup` |
| Look up which logins are stored | `loginLookup` | `internal/setup` |
| Change top-level lines of the user's config, or add a table at its end, in one write | `editLines` | `internal/config` |
| Write a file whole, so an ng that ends part way never leaves half of one, or stage it beside its place for the caller to move there | `atomicfile.Write`, `atomicfile.Stage` | `internal/atomicfile` |
| Write a file under `~/.config/ng` that must not be there, with its mode, or replace one through any link | `writeNew`, `replaceFile` | `internal/config` |
| Know whether the files under `~/.config/ng`, or ng's state file, can be read or written now | `checkUsable` | `internal/config` |
| Refuse a kind's file ng cannot use, wherever it was found | `ng.KindFile.Unusable` | `internal/ng` |
| Decode a TOML file a repo may ship, refusing one too large to decode safely | `decodeSmall`, with `ng.MostRepoTOML` | `internal/config` |
| Refuse a key ng does not know in a TOML file, and read a file a repo may ship strictly | `checkKeys`, `decodeStrict`, with `checkTables` for a value where a table goes | `internal/config` |
| Say which table of the settings file a bad value is in | `tableError` | `internal/config` |
| Turn a use case's error into a command's error and exit code | `commandError` | `internal/cli` |
| End a command: print what the run did, then return its error | `respond`, and `respondDiagnosed` for a run whose problems are diagnostics | `internal/cli` |
| Mark a row ok or not | `checkMark` | `internal/cli` |
| Print a checklist: its lines under their headings, then each fix, or as JSON | `checklistText`, `writeChecklist`, `newCheckJSON`, `newChecksJSON` | `internal/cli` |
| List rows under a menu's heading, each a mark, a name and how it stands | `stateRows`, `stateRow` | `internal/cli` |
| Print text | `writeText` | `internal/cli` |
| Indent text under a heading, leaving a blank line blank | `writeIndented` | `internal/cli` |
| Print a diagnostic as text | `writeDiagnostic`, or `writeDiagnostics` for a run's list | `internal/cli` |
| Print what a command says after its questions | `writeAfterQuestions` | `internal/cli` |
| Print JSON, naming an agent and its container, with a list that is never null | `writeJSON`, `agentJSON` and `newAgentJSON`, `orEmpty` | `internal/cli` |
| Word how a login stands, to a person or a program | `ng.CredentialState.Words` | `internal/ng` |
| List a row for each provider's login of each harness, with none for a harness ng does not support | `loginRows` | `internal/cli` |
| Print a table, or get its lines to print something between them | `writeTable`, `tableLines` | `internal/cli` |
| Say what a start, a stop or a removal found and did, in one wording for the commands, the screen and an orchestrator, an agent's or a service's | `ng.Agent.Started`, `ng.Agent.Ended`, `ng.Service.Stopped` and `ng.Service.Started`, worded by `endWords.say` and `startWords` | `internal/ng` |
| End `ng stop` and `ng rm`: say what they found and did, as text or JSON | `respondEnd`, `endLines`, `writeEndJSON` | `internal/cli` |
| End `ng service start`, `stop` and `restart`: say what they found and did, as text or JSON | `respondService` with `serviceResponse`, `writeServiceJSON` | `internal/cli` |
| Ask a question on the terminal, or know there is no one to ask, and hand the asker to a use case | `askerFor`, `terminalAsker`, `asker` and `orNone`, `screen` | `internal/cli` |
| Ask for one line of text in a menu | `terminalAsker.askText` | `internal/cli` |
| Word a question, a saved login, a new default harness, or a harness ng does not support | `providerQuestion`, `savedLogin`, `madeDefaultLine`, `unsupportedID`, `notSupported` | `internal/cli` |
| Mark the default harness in a list | `defaultMark`, and `markDefault` after a name | `internal/cli` |
| Know whether a command was given `--json` | `wantsJSON` | `internal/cli` |
| Show a numbered menu | `menu`, `menuPage`, `choice` | `internal/cli` |
| Hold subcommands | `newGroupCommand` | `internal/cli` |
| Refuse arguments, or read one the command may not have been given, and refuse flags that pick one thing several ways | `noArgs`, `atMostArgs`, `exactArgs`, `arg`, `exclusiveFlags` | `internal/cli` |
| Join words as a sentence does | `ng.InWords` | `internal/ng` |
| Colour text | `paint` | `internal/cli` |
| Know whether a terminal takes escape codes, and whether it says it shows full colour | `cli.IsDumbTerminal`, `cli.ShowsFullColor` | `internal/cli` |
| Pick the screen's colours for a terminal's background: a `palette` for text, and fills mixed from the background | `newTheme`, `darkPalette`, `lightPalette`, `contrast`, and `sessionColors` for a live session | `internal/screen` |
| Draw a line, a panel or a status on the screen, in the theme's colours | `theme.line` with `span`, `model.panel` with `box`, `theme.status` and `theme.badge` | `internal/screen` |
| Decide what enter does for an agent, and how the screen words it | `enterOn` | `internal/screen` |
| Cut or wrap text to a number of cells, or lines to a number of them | `cut`, `wrap`, `clamp`, and `wrapWords` or `wrapNames` for words or names that must stay whole | `internal/screen` |
| Say what keeps every agent, or the selected one, from being woken, on the screen's top bar | `model.wakingNotice`, with `model.runLight` | `internal/screen` |
| Compare a command's output to a file | `golden` | `internal/cli` tests |
| Run ng in a test, on a terminal or with none | `startNg`, `runNg` | `internal/cli` tests |
| Run a repo script in a test, read its exit code, and write the checksums line a release holds | `runScript`, `checksumLine` | root package tests |
| Check a harness's install lines, check it passes the args the settings file adds, check it begins with its opening, check the hub it writes in its config, read a file of its launch, or check what it reads in captured prompts, or read one, in a test | `harnesstest.CheckInstall`, `harnesstest.CheckArgs`, `harnesstest.CheckOpening`, `harnesstest.CheckHub`, `harnesstest.CheckPrompts`, `harnesstest.Prompt`, `harnesstest.File` | `internal/harness/harnesstest` |
| Fake a harness in a test | `ngtest.Harness` | `internal/ng/ngtest` |
| Fake starting a process in an adapter's test, answering every run alike or each in turn, or run the real docker in a test | `commandtest.Runner`, `commandtest.Always`, `commandtest.InOrder`, `commandtest.Docker` | `internal/command/commandtest` |
| Fake the folders below where ng check runs, reading their services and tracker files, and where each clone came from, in a test | `checkouttest.Tree`, `checkouttest.Settings`, `checkouttest.Trackers`, `checkouttest.Git`, `checkouttest.File`, `checkouttest.Checkout` | `internal/checkout/checkouttest` |
| Fake the settings file, the files ng ships, the Keychain, a prober, git's mirrors, with their locks, or ng's releases and installed program, or the state file the screen's sizes are kept in, in a test | `setuptest.Config`, `setuptest.Shipped`, `setuptest.Keychain`, `setuptest.Prober`, `setuptest.Git`, `setuptest.Releases` and `setuptest.Release`, `setuptest.Binary`, `setuptest.Layouts` | `internal/setup/setuptest` |
| Fake Docker, the settings, the kinds, the Keychain, the locks, or the mirrors with their locks, tracker files, trackers' scripts, gh tokens and the Mac's git name and email in a test of starting an agent, with the agent the tests work on running | `agenttest.Docker`, `agenttest.Settings`, `agenttest.Kinds`, `agenttest.Keychain`, `agenttest.Locks`, `agenttest.Tracker`, `agenttest.Apps`, `agenttest.TicketTracker`, `agenttest.Monorepo`, `agenttest.Tokens`, `agenttest.Identity`, `agenttest.UserStops`, `agenttest.APIFile`, `agenttest.Scratch` and `agenttest.Joined` for an agent made to reach `agenttest.Hub`, `agenttest.KnownTo` for what that hub knows of it, `agenttest.HubTokens`, `agenttest.Asked` for a request of the orchestrator `agenttest.Lead`, `agenttest.WaitsFor` for one that waits for the user, `agenttest.LeadsWorker` for a Docker that holds its worker, `agenttest.Teams` for one that lists a worker beside orchestrators, `agenttest.Container` or `agenttest.ContainerOf` for another kind, `agenttest.Ready`, `agenttest.ChangingDocker` for a Docker the test changes while it is watched, and `agenttest.Clipboard` and `agenttest.Mac` for the Mac's clipboard and files, and `agenttest.DiffArchive` for what a diff read prints, and `agenttest.Terminal` for a harness's terminal that ng types to | `internal/agent/agenttest` |
| Fake the service folders of a folder's checkouts and where each was cloned from, the services' locks, and Docker as the service use cases see it, with a service's copy and its users | `servicetest.Checkout`, `servicetest.Locks`, `servicetest.Docker`, `servicetest.Running`, `servicetest.Dir`, `servicetest.Monorepo`, `servicetest.Postgres`, `servicetest.User`, `servicetest.UserOf` for another service's, `servicetest.Held` for its container | `internal/service/servicetest` |
| Run a real harness on a fake model in a test, type to it, and wait for what `ng ls` says of it | `fakeModel`, `newWorkerOnFakeModel`, `onFakeModel`, `talkingAgent`, `listedAgent` | `cmd/ng` tests |
| Make a worker in a test on any harness ng ships, with a made-up login its provider takes, or put a quiet shell in its harness's place | `newWorkerOn`, `quietShell` | `cmd/ng` tests |
| Run a full-screen program on a terminal in a test, type to it, resize it, and wait for what it draws | `terminaltest.Terminal`, `onATerminal` for ng itself, and `sessionOn` for the live session on its screen | `internal/terminaltest`, `cmd/ng` tests |
| Fake this Mac's LaunchAgents and the `ng run` one keeps going, in a test | `ngtest.Launchd`, `ngtest.KeptGoing`, with `ngtest.LaunchAgentPlace` for where, and `setuptest.LaunchAgent` for a release's | `internal/ng/ngtest`, `internal/setup/setuptest` |
| Name a repo in a test, fake what a lock hands back to release, or read a service.toml written as its image and ports | `ngtest.Repo`, `ngtest.Closer`, `ngtest.ServiceSettings` | `internal/ng/ngtest` |

## Interfaces

Decided 2026-12-15.

- An interface is declared in the package that uses it, and lists only the methods that package calls.
- An adapter never names the interface it satisfies.
- An interface has at most about five methods.
- Two interfaces are swap points with several users, so each is declared once, in `internal/ng`: `Harness` and the service interface.
- A tracker is not a Go interface. It is a script on the Mac that ng runs, so no Go code names a tracker; `internal/tracker` runs the script.

```go
// in the start use case's file
type Containers interface {
    Find(ctx context.Context, name string) (ng.Container, bool, error)
    Create(ctx context.Context, spec ng.ContainerSpec) error
}
```

## Plan, then apply

Decided 2026-12-15.
Everything that changes the machine runs in three steps: `start`, `stop`, `rm`, `setup`, `ng service`, and the runner's loop.

1. Snapshot: adapters read what exists now.
2. Plan: a pure domain function compares the snapshot to what is wanted and returns a list of actions. It does no I/O.
3. Apply: the use case runs the actions in order through the adapters.

- A second run changes nothing, because nothing differs. It may still plan a check that only reads, as `ng start` checks a running agent's login, or set again a value it owns, as `ng start` sets the git name and email of an agent that clones a repo.
- Nothing changes until the whole plan exists.
- A refusal that needs what only an adapter knows comes from the use case, before anything changes: `ng start` refuses a kind's `Dockerfile` as it reads the kind's files, because building it needs ng-base's tag.
- The use case holds a per-agent lock from snapshot to the end of apply.
  A run that asks, and shares a lock with one that waits for it, asks before it takes the lock and reads again under it, refusing when what it asked about changed: `ng service stop` asks which agents a stop cuts off, so `ng service start`, which waits, never waits on a question.
- Every action tolerates "already exists" and "already gone".
- There is no rollback. An interrupted run leaves things partly done, and the next run plans and finishes what is left.
  There are four exceptions. Ctrl-C during `ng start` removes the container when the plan held `create-container` and the harness was not yet ready, so a cancelled start never leaves a login in a container no one asked for. Once the harness is ready the agent is the user's, and Ctrl-C keeps it. A cancelled restart keeps its container, and with it the conversation.
  The other three remove only a container an orchestrator's request made whose harness never came up: one the hub will not give to that orchestrator, one a request left half made when its orchestrator is gone, and one left half made that no longer fits `max_workers`.
- A wake takes no per-agent lock, since a start can hold one for minutes and a wake changes nothing a start plans from. In its place each key is typed by one exec that first checks that the terminal stands as ng last saw it.
  ng types only once no one pressed a key for 5 seconds, since a busy harness shows a key late, and tmux's own time of the last key is part of that check.
  Where the harness has a stash that is safe and free, the harness does not draw full screen, and the agent is waiting or done, ng sets what the prompt holds aside, pastes its line and sends it as one command of tmux's.
  A key of the user's then lands before all of it, and is set aside too, or after it, so none is sent.
  Only text the user stashes unseen while the harness is frozen could be.
  A command typed unseen then stays in the stash, not sent, until the user's own stash key brings it back.
  Everywhere else two gaps are left in which ng could send a key of the user's: the moment inside that exec, and a harness that freezes for over 5 seconds just after it drew ng's line, while the user types and then pauses.
- The per-agent lock is an operating-system lock on a file in `~/.local/state/ng/locks`, taken without waiting. A second run that finds it held changes nothing and says so. The lock ends with the process, however it ends.
- Fetching or making a repo's mirror takes that repo's lock too, in the same folder, and waits for it, so two changes to one mirror never run together.
  Making it looks at the mirror again once it holds the lock, and plans again from what it finds, so a mirror another ng made meanwhile is fetched and not made twice.
  Only a fetch or a make holds it, never a read of the mirror.
- `--check`, and the "why" in `ng ls`, are the plan, printed.
- An orchestrator's request runs the same use cases, with two steps more, both in the hub's store.
  Under the worker's lock, before the plan, ng records that the request is begun, when the worker last started and whether it runs, and reads whether it may be carried out.
  A new worker is given to its orchestrator once its container is made and before it runs, so an agent that runs is never no one's by mistake.
  The user taking the worker back, or handing it to another orchestrator, refuses every request still open about it in the same transaction, so an answer found since is dropped.
  A run that died is planned again from those: a worker that started since is not started or stopped again, and only an answer the hub kept closes the request.
  Such a start also holds a place among the workers that run until it ends, when Docker lists the worker if it runs, so two starts at once never pass `max_workers` together.
- With `approve_requests` on, a request ends its run with `ErrWaitsForUser` once its whole plan exists and before any of it is applied, so it holds no lock and no place under `max_workers` while the user reads it.
  After the yes it is begun and planned again from what is there then, so all that refuses a request still does, and it is refused when it would do something else than what the user read.
- An orchestrator's request to read its worker changes nothing, so it takes no per-agent lock and never waits behind a long start.
  It asks the hub whose the worker is before it reads, and once it has read it finds the agent again, and refuses what it read when another agent has the name by then.
- A snapshot that is costly and that only some plans need is read when a first plan asks for it, then the run plans again: an orchestrator's removal reads what would be lost only once nothing else refuses it, with `ng.RemovePlan.ReadLost`, and `ng start` looks a ticket up, fetching every mirror and asking its tracker, only once the plan has refused nothing else, with `ng.StartPlan.ReadTicket`, which says whether the plan needs the ticket's details or only its tracker.
  It reads the name and email of this Mac's global git config only for an agent that clones a repo, and only when the `[git]` table of `config.toml` leaves out a name or an email, with `ng.StartPlan.ReadGitIdentity`, and refuses a plan that asks again for what it has read.
  It reads a new agent's kind files, and looks for its kind's image, only once a plan says which repo the agent clones, then plans again.
  It reads the `app.toml` files of every repo a new agent clones just before those, once the plan has refused nothing, and refuses the start before anything is made when one cannot be used.
  It looks at and fetches the mirrors of a new agent on a name only once the plan has refused nothing else, with `ng.StartPlan.ReadMirrors`; looking a ticket up already does it for every listed repo.
  It reads the children of a new agent's ticket only when no kind was named, once the ticket is read and the plan has refused nothing else, with `ng.StartPlan.ReadChildren`, and picks the kind before the kind's files are read.
  It asks the hub which agents it knows, in its container, only for an agent already made to reach it while the hub is up, with `ng.StartPlan.ReadHubMembers`; a new agent is made known whatever the hub knows.

## Errors

Decided 2026-12-15.
Passing and checking errors follows Go's conventions.
What the user sees is a diagnostic, modelled on Terraform's diagnostics and Kubernetes' status reasons.

```go
type Diagnostic struct {
    Severity Severity // Error or Warning
    Reason   Reason   // NotFound, AlreadyExists, NotRunning, ...
    Summary  string   // "Docker Desktop is not running"
    Detail   string   // "docker info: connection refused"
    Fix      string   // "open -a Docker"
}
```

- Adapters return plain Go errors and never write user-facing text.
- Use cases turn an error into a diagnostic when they know the reason and the fix.
- A use case returns a list of diagnostics, so one run reports every problem.
- Code branches on `Reason`, never on message text.
- Commands are the only place that prints a diagnostic or picks an exit code.
- `--json` prints the same fields.
- A long-running edge, such as the hub, logs what it cannot tell its caller to an `*slog.Logger` that `cmd/ng` hands it, and never both logs and returns the same error.

| Exit code | Meaning |
| --- | --- |
| 0 | Success, and a server such as `ng hub serve` or `ng run` that stopped cleanly when told to, by Ctrl-C or a stop signal (decided by Nick 2026-12-31, on #202, so Docker and launchd never read a planned stop as a crash) |
| 1 | Error |
| 2 | It ran, and left work it could not do: `--check`, or a question with no terminal to ask it on |
| 130 | Cancelled with Ctrl-C, for any command but a server |

## Package layout

Decided 2026-12-15.
Domain types live in one package named for the project, and every other package is named for the thing it acts on or wraps.
Terraform's layout is the closest model.

```
source.go                    -  the root package: ng's own source, embedded for the hub's image, and the checks of the whole repo
cmd/ng/                      5  wiring
internal/cli/                4  commands
internal/screen/             4  the full-screen list of agents, and their live sessions
internal/hub/                4  MCP server
internal/runner/             4  the ng run loop
internal/agent/              3  start.go, choices.go, pick_kind.go, stop.go, user_stop.go, remove.go, hand.go, request.go, decide.go, list.go, workers.go, children.go, mirrors.go, apps.go, watch.go, last_lines.go, wake.go, waking.go, read.go, logs.go, diff.go, lost.go, paste.go, screenshot.go, copy.go, hub.go, hub_status.go, hub_stop.go, hub_logs.go
internal/setup/              3  setup, doctor, harness login, repos, installing a tracker, updating ng, and the screen's panel sizes
internal/setup/setuptest/    -  fakes for tests of setup and its commands
internal/agent/agenttest/    -  fakes for tests of the agent use cases and their commands
internal/service/            3  start.go, stop.go, restart.go, pick.go for whose service a run means and its copy: the shared services agents use
internal/service/servicetest/ -  fakes for tests of the service use cases and their commands
internal/epic/               3  scheduling
internal/brain/              3  sync.go
internal/checkout/           3  check.go: what ng check finds across the checkouts below a folder
internal/checkout/checkouttest/ -  fakes for tests of the checkout use cases and their commands
internal/message/            3  siblings.go, send.go, answer.go, inbox.go, ack.go, mailbox.go: what agents do through the hub to reach one another
internal/request/            3  ask.go: what an orchestrator asks the Mac to do to its workers through the hub
internal/ng/                 1  Agent, Diagnostic, plans, Harness, tracker files and tickets
internal/ng/ngtest/          -  fakes of the interfaces internal/ng declares
internal/brainindex/         2  the brain's local full-text index
internal/docker/             2
internal/docker/image/activity/ -  the program in ng-base that runs the harness and saves what it signals
internal/tracker/            2  runs a tracker's script
internal/gh/                 2  the gh program, which setup checks and which gives an agent on a ticket its token
internal/harness/harnesstest/ -  what the tests of every harness share
internal/harness/claudecode/ 2
internal/harness/opencode/   2
internal/keychain/           2
internal/clipboard/          2  the Mac's clipboard
internal/macfile/            2  the files on this Mac a user hands an agent or points ng at
internal/release/            2  ng's releases on GitHub, over HTTPS with no token
internal/install/            2  the ng program installed on this Mac, which ng update replaces
internal/launchd/            2  the LaunchAgents that have macOS keep ng run going
internal/lock/               2  one lock file per agent, and the starts orchestrators hold
internal/config/             2  the files under ~/.config/ng, and ng's state file in ~/.local/state/ng
internal/store/              2  what the hub knows: agents, their tokens' hashes, orchestrators, messages, requests and the audit
internal/sqlitefile/         -  opens a SQLite file only ng writes, for internal/brainindex and internal/store
internal/atomicfile/         -  writes a file whole, for internal/config, internal/install and internal/launchd
internal/git/                2
internal/terminaltest/       -  a pseudo-terminal for the tests of whatever draws on one
internal/command/            0  Runner
internal/command/commandtest/ -  the fake Runner adapter tests share
```

- A use-case package is named for the thing it acts on, with one file per use case.
- No package is named `domain`, `util`, `common` or `helpers`.
- `architecture_test.go` holds the table of allowed imports and fails when a package makes any other, or when a package exists that the table does not name.
  A new package is added to this document and to that table in the same pull request.
- `internal/ng` is split only when it outgrows one package.
- The engineering commands (`gen`, `db`, `test`, `deploy`) get their layer 3 packages when those features are shaped.

## Testing by layer

Decided 2026-12-15.
The rules every test follows are in `CODING_STANDARDS.md`.
This table says what each layer must prove.

| Layer | Tested with | Must prove |
| --- | --- | --- |
| `ng` | Plain table tests, no fakes | Every plan: this snapshot in, these actions out |
| Use cases | Small hand-written fakes of their own interfaces | The actions, the diagnostics, and that a second run changes nothing |
| Adapters | `commandtest.Runner` feeding canned output | Parsing; plus tests against real Docker behind the `docker` build tag |
| Commands | Golden files | Text output, `--json` output and exit codes |
| Hub | Real HTTP and real SQLite | Tool calls, roles, and message delivery |
| Whole system | Real containers behind the `docker` build tag | Isolation: tests that try to cross between agents and fail |

- Every use case has a test that runs it twice and asserts the second run changes nothing.
- No mocking library. A fake is a hand-written struct with the interface's methods.
- A fake that two packages' tests need lives once, in a test-only package named for the package it serves, as `setuptest` serves `setup`.
