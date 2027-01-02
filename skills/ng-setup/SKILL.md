---
name: ng-setup
description: Set up and configure ng, NorthGain's engineering CLI. Use for any question or change about ng setup, the files under ~/.config/ng, or a key in config.toml. Holds every config file and key ng knows; the key table is checked against ng's code by a test.
---

# ng setup and config

This file is the whole truth about ng's setup and config.
A test in ng's repo fails when the key table below and ng's code disagree, so that table is never out of date.
The rest is kept true by a rule: a change to ng's setup or config updates this file in the same pull request.

## Rules

1. A fact about ng comes from this file or from the output of a command this file names. Nothing else.
2. This file covers ng's setup and config only. A config file, a key, or an `ng setup` flag that this file does not list does not exist: say "ng has no such setting". Never invent one, and never carry one over from another tool. For any other ng command, run `ng --help` and read the answer.
3. What is true on this machine is never recalled. Run `ng setup --check --json` and read the answer.
4. ng never installs a program, and neither do you. The one thing it installs is its own LaunchAgent, which `ng setup` does. A fix is a command you show the user to run.
5. Never ask for a secret in chat, and never print or store one.
6. When this file and what ng does disagree, ng is right. Stop, tell the user, and say this skill needs fixing.

## Commands

| Command | What it does | Changes the machine |
| --- | --- | --- |
| `ng setup --check` | Prints the checklist. | No |
| `ng setup --check --json` | The same facts as JSON. Use this one. | No |
| `ng setup` | Writes the default `config.toml` when there is none, removes each kind file an older ng wrote and the user never edited, makes the mirror of each listed repo that has none, and installs the LaunchAgent that keeps `ng run` going. Then it prints the checklist, where a check says `wrote` or `removed` and the path. It never adds a harness or logs in by itself. On a terminal it then offers the "What next?" menu described below. | `config.toml`, unedited kind files an older ng wrote under `agents/`, the mirrors of listed repos, the LaunchAgent's file in `~/Library/LaunchAgents/` and its log, and the directories above them when they are missing; through the menu, `harnesses` and `default_harness` in `config.toml`, the harnesses' Keychain entries, `[[repos]]` tables, the repos' mirrors and the files of a tracker ng ships under `trackers/` |
| `ng setup --json` | The same, but it never asks anything, and `applied` lists what it changed. | Only `config.toml`, the kind files an older ng wrote, the mirrors of listed repos and the LaunchAgent, as above |
| `ng harness add <harness>` | Adds a harness ng supports to `harnesses` in `config.toml`, and makes it the default harness when there is none. On a terminal it then offers a login to one of its providers, which can be skipped. | `config.toml`'s `harnesses` and `default_harness` lines, and the login's Keychain entry when the user logs in |
| `ng harness add <harness> --json` | Only adds, never asks, and prints the result as JSON. Use this one. | `config.toml`'s `harnesses` and `default_harness` lines |
| `ng harness default <harness>` | Makes an added harness the default harness. | `config.toml`'s `default_harness` line |
| `ng harness default <harness> --json` | The same, and the result as JSON. Use this one. | As above |
| `ng harness ls` | Lists each added harness and each of its providers, and whether a login to it is stored. | No |
| `ng harness ls --json` | The same facts as JSON. Use this one. | No |
| `ng harness login <harness> [provider]` | Runs the login of one provider of an added harness, whatever is stored, and replaces the stored login with the new one. | That login's Keychain entry |
| `ng harness logout <harness> [provider]` | Removes logins of an added harness from the Keychain, after a confirmation. The harness stays added. | Those logins' Keychain entries |
| `ng harness logout <harness> [provider] --yes --json` | The same without the confirmation, and the result as JSON. Use this one. | As above |
| `ng harness rm <harness>` | Logs out of every provider of an added harness, then takes it out of `harnesses` in `config.toml`, after a confirmation. Removing the default harness empties `default_harness`. | The harness's Keychain entries, and `config.toml`'s `harnesses` and `default_harness` lines |
| `ng harness rm <harness> --yes --json` | The same without the confirmation, and the result as JSON. Use this one. | As above |
| `ng repo add <url>` | Makes a mirror of the repo under `~/.cache/ng/repos`, or fetches the mirror it has, then adds a `[[repos]]` table to `config.toml` when the repo is not listed. | The repo's mirror, and a `[[repos]]` table at the end of `config.toml` |
| `ng repo add <url> --json` | The same, and the result as JSON. Use this one. | As above |

`ng setup` takes no arguments and has no other flags besides `--help`.

`ng setup` asks questions only when both its standard input and its standard output are a terminal and `--json` is not given.
Run from an agent's shell it has no terminal, so it never asks: it prints the checklist, and exits 2 when a check is open.
Harnesses are optional. Every check in the `Harnesses` group, and the `Harnesses` check itself, is a warning (`"severity": "warning"` in JSON): it is printed with its fix but is never open, so it never makes setup exit 1 or 2 and never makes `ready` false.
The group ends with a check named `Default` whenever a harness is added. It is `ok` and names the default harness when `default_harness` is an added harness, `missing` when `default_harness` is empty, and `broken` when it names a harness that `harnesses` does not hold or that ng does not support. Its fix is `ng harness default <harness>`.
The exceptions are errors: a `config.toml` ng cannot use, where the `Harnesses` check fails beside the `Config` check, and a name in `harnesses` that ng does not support.
The fix for such a name is `ng harness rm <name>`, given only when the name is lowercase letters, digits and dashes. Any other name has no fix: the user edits the line by hand.
Each repo `config.toml` lists is one check in the `Repos` group, named for the repo, such as `github.com/northgain/cli`. Repos are not optional once listed, so these checks are errors.
A repo's check is `ok` when its mirror is there, and says `wrote` and the mirror's path when this run made it. With `--check`, it is `missing` when nothing is where its mirror goes, with the fix `ng setup`. When git could not make the mirror, it is `missing` with git's reason, "ng could not mirror" the repo, and no fix, and the rest of setup still runs. It is `broken` when something other than a mirror of the repo is there, which has no fix: ng never removes it, and the user moves it away. It is also `broken`, with no fix, when git could not look at the mirror.
With no repo listed there is no `Repos` check.
The `ng run` check says whether macOS keeps `ng run` going, as "ng run and its LaunchAgent" below says. It is an error, with the fix `ng setup`.
A Claude can add a harness with `ng harness add <harness> --json`, but cannot log in for the user. To log in, tell the user to run `ng setup` in their own terminal and pick Harnesses, or to run `ng harness login <harness>`.

A login goes like this, from the menu or from `ng harness login` or `ng harness add`:

1. The user picks the harness.
2. When the harness has more than one model provider, ng lists the providers and the user types the number of one. Claude Code has one, `anthropic`, so it never asks. OpenCode has three: `anthropic`, `openai` and `xai`.
3. ng prints how to make the provider's token. ng never runs a harness, or any other program, to log in. For Claude Code the user runs `claude setup-token` themselves, on any machine with Claude Code, and copies the token it prints. For OpenCode the user creates an API key in the provider's console, whose address ng prints.
4. ng asks for the token without showing what is typed. A paste of more than one line is refused and asked for again.
5. A token of the wrong shape is refused with what was expected, and asked for again. Claude Code takes only a token `claude setup-token` gives, which starts with `sk-ant-oat`. OpenCode takes an API key: `sk-ant-api` for `anthropic`, `sk-` for `openai`, `xai-` for `xai`.
6. ng stores the login in the Keychain, replacing the one stored only once the new one is in hand.

On a terminal, after the checklist and the items that are not ok, `ng setup` asks "What next?" with 1. Harnesses, 2. Repos, 3. Install tracker and 4. Exit. It asks whether or not checks are open.
`--check`, `--json` and a run with no terminal never show this menu.

1. Harnesses lists every harness ng supports, added or not. An added harness shows one row for each provider, with `logged in`, `not logged in`, `malformed` or `unknown`. The default harness has a `*` after its name. A harness not added shows one row marked `not added`. A harness in `config.toml` that ng does not support shows as "not supported by this ng" and cannot be picked.
   It then lists each harness by number, then Back.
2. Picking an added harness offers Log in, Log out, Make default, Remove and Back. Log out is shown only when a login may be stored, and Make default only when the harness is not the default.
   Log in always lists every provider, even when there is one, then Back, because the token prompt after it has no way back. For a harness with more than one provider, Log out lists those with a login, then Back.
   Log in runs steps 3 to 6 above, as `ng harness login` does. Log out asks the same question as `ng harness logout`, and Remove the same as `ng harness rm`. Make default does what `ng harness default` does, and asks nothing.
   After a removal the menu goes back to the Harnesses list, where the harness shows as not added. Answering no stays on the harness's menu.
3. Picking a harness not added offers Add and Back. Add runs `ng harness add`'s steps, so its login can be skipped.
4. After each action the result is printed with a green `✓`, or a failure with a red `✗`, and the same harness's menu comes back with its states read again. A failure never ends setup. A paste of more than one line at a menu ends setup with exit 1, so the rest of the paste is never taken as answers.
5. Repos lists each repo `config.toml` lists, once, in its order, with `mirrored`, `missing`, `not a mirror` or `unknown`, or "No repo is added yet." It then offers Add a repo and Back.
   Add a repo asks for the repo's https or ssh address, shown as it is typed. An empty answer goes back. An address runs `ng repo add`'s steps and prints what they did, and the Repos page comes back. An address ng cannot use, or a mirror in the way, is shown with why after a red `✗`, and nothing changes.
6. Install tracker lists each tracker ng ships, with `installed`, `edited`, `not installed`, `outdated` or `broken`, then each by number, then Back. ng ships one, `github-projects`.
   Picking one copies its files into `trackers/<tracker>/`, by the rule under Files, prints each file it wrote and each it left because the user edited it, and says where the tracker's settings go. The page then comes back. A file ng cannot use, such as a folder in its place, is shown after a red `✗`, and nothing changes.
7. Picking Exit makes setup check everything again. When anything changed, it prints the checklist again. The exit code comes from that second check.

Ctrl-C at any question or menu stops setup with exit 130, and keeps whatever was already done. Back is the only way up a level.

`ng harness add <harness>` adds a harness, for a second harness or one removed before.
`<harness>` is the ID of a harness ng supports: `claude-code` or `opencode`.
Any other name, or none, exits 1 and the error lists the supported ones.
It adds the ID to `harnesses` in `config.toml`, changing no other line, and the harness stays added whatever the login after it does.
When it added the harness and `default_harness` is empty, it then sets `default_harness` to the harness, and prints the harness's name and "is now the default harness." A default that is set is never changed by an add, and a harness already added is never made the default: use `ng harness default`.
On a terminal it then asks "Added", the harness's name, and "Log in now?", and lists the harness's providers then Skip, even when there is one provider.
Picking a provider runs steps 3 to 5 above, and prints "Saved the", the harness's name, the provider, and "login in the Keychain."
Skip exits 0. Ctrl-C exits 130. A failed login exits 1.
With no terminal it only adds, prints "Added", the harness's name, and exits 0.
A harness already added changes nothing, prints its name and "is already added.", offers no login, and exits 0.
Whenever the harness ends with no stored login, the last line is "Not logged in yet: run ng harness login <harness>".
`--json` never asks. It prints `{"harness": "<id>", "added": <bool>, "made_default": <bool>, "login": "logged in|not logged in|unknown"}`, where `added` is false for a harness already added and `made_default` is true when this run added it and made it the default, and exits 0.
When no provider has a good login and the Keychain could not be read for one, it exits 1 after the add, prints no "Not logged in yet" line, and its JSON says `"login": "unknown"`. A good login to any provider is enough to say it is logged in.
With no `config.toml` it exits 1 and says to run `ng setup`. A `config.toml` ng cannot read exits 1 with the path and the reason.

`ng harness default <harness>` makes an added harness the default: it sets `default_harness` in `config.toml` to its ID, changing no other line.
`<harness>` is the ID of a harness in `harnesses` that ng supports. Any other name, or none, exits 1 and the error lists the valid ones.
It prints the harness's name and "is now the default harness.", or "is already the default harness." when it changed nothing. It asks nothing, with or without a terminal.
`--json` prints `{"harness": "<id>", "changed": <bool>}`.
When `config.toml` cannot be changed by one line it exits 1 and the error names the line to set by hand.
With no `config.toml` it exits 1 and says to run `ng setup`. A `config.toml` ng cannot read exits 1 with the path and the reason.

`ng harness login <harness> [provider]` logs in again, for a login that stopped working or to add another provider.
`<harness>` is the ID of a harness in `harnesses`, such as `claude-code`.
`[provider]` is the ID of one of its providers. Left out, ng asks for it only when the harness has more than one.
It then runs steps 3 to 5 above, and prints "Saved the", the harness's name, the provider, and "login in the Keychain."
The stored login is replaced only once the new one is in hand: a failed login exits 1, and Ctrl-C exits 130, and both leave the old one in place.
A harness that is not added, or a provider the harness does not have, exits 1 and the error lists the valid names.
With no terminal it asks nothing, says it needs a terminal, and exits 2. Tell the user to run it in their own terminal.

`ng harness logout <harness> [provider]` removes a login from the Keychain, and leaves `config.toml` as it is, so the harness stays added.
`<harness>` is the ID of a harness in `harnesses`, and `[provider]` the ID of one of its providers.
Left out, ng asks for the provider only when the harness has more than one.
It then asks "Remove the", the harness's name, the provider, and "login from the Keychain? [y/N]". Only `y` or `yes` removes it. Any other answer prints "Nothing removed." and exits 0.
It prints "Removed the", the harness's name, the provider, and "login from the Keychain." for each login it removed.
A login that is not stored changes nothing: it prints "The", the harness's name, the provider, and "login was already gone." and asks nothing.
`--yes` skips the confirmation. With `--yes` and no provider named, it removes the login to every provider of the harness.
`--json` never asks. It prints `{"harness": "<id>", "removed": [...], "already_gone": [...]}`, which list providers.
Without `--yes`, and with no terminal or with `--json`, it asks nothing, removes nothing, says it needs `--yes`, and exits 2.
A Keychain failure exits 1. The logins removed before it are still printed, and a rerun reports them as already gone.
A harness that is not added, or a provider the harness does not have, exits 1 and the error lists the valid names. Ctrl-C at a question exits 130 and removes nothing.
Run it only when the user asks for the logout, and name the login you are about to remove first.

`ng harness rm <harness>` removes a harness: it logs out of every provider of the harness, then takes the harness out of `harnesses` in `config.toml`, every copy of it.
`<harness>` is any ID in `harnesses`, also one ng does not support, which has no logins, so only its line changes.
Before it changes anything it looks up which logins are stored. A Keychain that does not answer then exits 1, changes nothing, and says the Keychain did not answer.
It asks "Remove", the harness's name, and "?". When logins are stored it adds "This logs out of" and their providers, such as "anthropic and openai". When no other harness ng supports is added it adds "It is your only harness, so no agent can start until you add one." It ends "[y/N]".
Only `y` or `yes` removes it. Any other answer prints "Nothing removed." and exits 0.
It prints each login removed and each already gone in `ng harness logout`'s words, then "Removed", the harness's name, and ".".
When the harness was the default harness, it empties `default_harness` before it takes the harness out, never makes another harness the default, and prints a last line: the harness's name and "was the default harness, and now there is none: run ng harness default <harness>".
`--yes` skips the confirmation. `--json` never asks. It prints `{"harness": "<id>", "removed": [...], "already_gone": [...], "removed_from_config": <bool>, "no_default": <bool>}`, where the lists hold providers and `no_default` is true when the harness was the default.
Without `--yes`, and with no terminal or with `--json`, it asks nothing, removes nothing, says it needs `--yes`, and exits 2.
The logins go first. When `config.toml` cannot be changed by one line it exits 1, still prints the logins it removed, and the error names the line to set by hand. A rerun reports them as already gone and finishes.
A name that is not in `harnesses` exits 1 and the error lists the names that are. Ctrl-C at the question exits 130 and removes nothing.
Run it only when the user asks for the removal, and name the harness you are about to remove first.

`ng harness ls` prints one row for each harness in `harnesses` and each of its providers, in the file's order, under `HARNESS`, `PROVIDER` and `LOGIN`.
`LOGIN` is `logged in` for a well-formed stored login, `not logged in` for none, `malformed` for one the harness rejects, and `unknown` when the Keychain did not answer.
A harness in `harnesses` that ng does not support is one row with provider `-` and `not supported by this ng`. An ID that is not lowercase letters, digits and dashes is shown in double quotes, with escapes.
Before `HARNESS` is a column one character wide with no heading: it holds `*` on each row of the default harness, and a space on every other row.
With no harness added it prints "No harness added yet: run ng harness add <harness>".
`--json` prints `{"harnesses": [{"harness": "<id>", "supported": <bool>, "default": <bool>, "logins": [{"provider": "<id>", "state": "logged in|not logged in|malformed|unknown", "reason": "..."}]}]}`.
`reason` says why a login is `malformed` or `unknown`, and is empty otherwise. An unsupported harness has an empty `logins`.
It exits 0, also when a login is `unknown`.
Once the Keychain gives no answer for 10 seconds, ng asks it about no more logins in that look, and every login after it is `unknown`. `ng setup` looks up logins the same way, and looks again after a login, when it asks the Keychain anew.
With no `config.toml` it exits 1 and says to run `ng setup`. A `config.toml` ng cannot read exits 1 with the path and the reason.

Exit codes:

| Code | Meaning |
| --- | --- |
| 0 | Ready: no check is open. Warnings about harnesses or their logins may remain. |
| 1 | `ng setup` ran on a terminal and checks are still open, or an error. |
| 2 | Checks are open and this run could not ask about them: `--check`, `--json`, or no terminal. |
| 130 | Cancelled with Ctrl-C. |

`ng repo add <url>` adds a repo agents work on.
`<url>` is the repo's https address, such as `https://github.com/northgain/cli`, or its ssh address, such as `git@github.com:northgain/cli.git` or `ssh://git@github.com/northgain/cli.git`. A port in an ssh URL is allowed.
ng names a repo by its host and path, so every address of one repo names the same repo: `github.com/northgain/cli`. The host is read in lowercase, the path keeps its case, and a `.git` or `/` at the end is dropped. Two names that differ only in capitals are one repo, as GitHub and the Mac's disk treat them.
ng refuses an address that is empty, has a space at either end, starts with `-`, holds a password or token, is a path on this Mac, uses any scheme but `https` or `ssh`, or has a part that is not letters, digits, `.`, `_` and `-`, that starts with `.`, or that ends `.git` before the last part. Its refusal never repeats the address. It prints "ng cannot use that address as a repo" and why, and exits 1.
The mirror is a bare copy of every branch and tag, made with git's `--mirror` under `~/.cache/ng/repos/<host>/<path>.git`, such as `~/.cache/ng/repos/github.com/northgain/cli.git`, with the directories above it mode 0700. git uses the user's own credential helper and never asks for a password.
A new repo is mirrored first, then listed, so a repo git cannot clone is never listed. It prints "Mirrored", the repo's name, "into" and the mirror's path, then "Added", the repo's name and ".".
A repo already listed, by any of its addresses, is not listed again, and keeps the address it was listed with. It prints the repo's name and "is already added.", then fetches the mirror, deleting branches the remote deleted, and prints "Fetched", the name, "into" and the path. When its mirror is missing it makes it, and prints "Mirrored" in place of "Fetched".
A mirror that is there for a repo not listed is fetched, then the repo is listed.
When something other than a mirror of the repo is where its mirror goes, ng changes nothing, prints that the path "is not a mirror of" the repo and what it is, and exits 1.
When git cannot look at the mirror, or the home directory is not known, ng changes nothing, prints "ng could not check the mirror of" the repo and why, and exits 1.
When the mirror is made and `config.toml` then cannot be changed, it still prints the "Mirrored" line, then exits 1 with the reason. A rerun fetches the mirror and lists the repo.
`--json` prints `{"name": "<name>", "url": "<url>", "mirror": "<path>", "added": <bool>, "already_added": <bool>, "mirrored": <bool>, "fetched": <bool>, "diagnostics": [...]}`, where `added` is true when this run listed the repo, and `already_added` when it was listed before. A refused address leaves `name`, `url` and `mirror` empty, and has the diagnostic.
It asks nothing, with or without a terminal. With no `config.toml` it exits 1 and says to run `ng setup`. A `config.toml` ng cannot read exits 1 with the path and the reason.

## Reading the JSON

```json
{
  "ready": false,
  "applied": [],
  "checks": [
    {
      "name": "Config",
      "state": "broken",
      "diagnostic": {
        "severity": "error",
        "reason": "Unusable",
        "summary": "ng cannot use its config file",
        "detail": "...",
        "fix": ""
      }
    }
  ]
}
```

- `applied` is a list of what this run changed, in order. `write-default-config` means it wrote `config.toml`. `remove-kind-file` means it removed a kind file an older ng wrote, once for each file. `make-mirror` means it made the mirror of a listed repo, once for each repo. `install-launch-agent` means it installed the LaunchAgent, or wrote its file and launchd then refused it or its `ng run` did not run, when the check is `broken`, and `start-launch-agent` that it started an `ng run` that was stopped. What the menu changes is not in `applied`.
- `state` is `ok`, `missing`, `broken` or `outdated`. Only a kind file and `ng run` can be `outdated`. A kind file is when an older ng wrote it and the user never edited it, and a run of `ng setup` removes it. `ng run` is when its LaunchAgent's file is not as this ng writes it, and a run of `ng setup` writes it again.
- `wrote` is on the `Config` check, a repo's check and the `ng run` check, only in the run that wrote the file or made the mirror, and holds its path. `removed` is on a kind file's check, only in the run that removed it, and holds its path.
- Each of the `worker` kind's files an older ng wrote, `worker/agent.toml` and `worker/prompt.md`, is one check, named for the file, with `"group": "Agents"`, only while this Mac holds a copy, and in the run that removed it. When ng cannot look for the kind files there is instead one check named `Agents` with no group.
- `default` is on the `Default` check when it is `ok`, and holds the ID of the default harness.
- `diagnostic` is present only when the state is not `ok`.
- Each added harness is one check, named for the harness, with `"group": "Harnesses"`. Its `logged_in` lists the providers it has a stored login to, when there are any.
  With no harness added, or a config file ng cannot use, there is instead one check named `Harnesses` with no group.
- Each listed repo is one check, named for the repo, with `"group": "Repos"`.
- `fix` is a command for the user to run. When it is empty, ng knows no command that fixes it: show `detail` and do not guess one.
- The checks and their fixes are whatever the command prints. Do not list them from memory.

## The Keychain

ng keeps one login per harness and model provider in the login Keychain: the entry whose service is `ng` and whose account is the harness's ID and the provider's ID joined by a dot, such as `claude-code.anthropic`.
A harness is logged in when any of its providers has a good login. `ng setup`, `ng harness add` and `ng harness ls` all judge it this way, with the same 10-second limit on the Keychain. A Keychain that gives no answer within it, for example while a password dialog waits, leaves the logins it did not read `unknown`.
`ng setup` reads these entries to check them and writes one after a login. `ng harness add` reads them with the same check as `ng setup` to say whether a harness is logged in, and writes one after a login. `ng harness login` writes one in place of what is there. `ng harness logout` and `ng harness rm` remove them. No other command touches them.
When reading a login finds no secret, ng looks again without reading the secret. If the entry is there, ng reads it once more, and if that read also finds nothing, the login is one ng could not check, never one that is missing.
Never read, print or change these entries yourself, other than through `ng harness logout` or `ng harness rm`.
An entry whose account is only `claude-code`, written by an earlier build, is not read or removed by ng. The user removes it with `security delete-generic-password -s ng -a claude-code`.

## Files

ng keeps its config in `~/.config/ng/`.
ng creates the directory with mode 0700 when it is missing, and does not check or change the mode of one that exists.
It holds these files.

| File | What it is | Who writes it |
| --- | --- | --- |
| `config.toml` | ng's settings. | `ng setup` writes it once, with mode 0600, when it is missing. After that the user edits it, and `ng setup`, `ng harness add`, `ng harness rm` and `ng harness default` change only the `harnesses` and `default_harness` lines, when the user adds or removes a harness or picks the default. `ng repo add` and the menu's Repos add a `[[repos]]` table at its end. |
| `agents/<kind>/agent.toml` | Optional. A kind's settings on this Mac, used when the repo has none. | The user. `ng setup` no longer writes the `worker` kind's, and removes a copy an older ng wrote that the user never edited. |
| `agents/<kind>/prompt.md` | Optional. A kind's instructions to the harness on this Mac, with placeholders for the agent's ticket, used when the repo has none. `ng start` fills them and hands the text to a new agent's harness. | The user. `ng setup` no longer writes the `worker` kind's, and removes a copy an older ng wrote that the user never edited. |
| `agents/<kind>/Dockerfile` | Optional. Tools a kind's agents need, added to `ng-base`, used when the repo has none. Any other file in the folder is there for it to `COPY`. | The user. `ng setup` never writes or checks it. |
| `trackers/<tracker>/ng-tracker` | Optional. A tracker's script: the program that talks to the tracker, by the contract below. `ng start` runs it on a ticket, and when it is missing says the tracker is not installed on this Mac, with the fix `ng setup`, then Install tracker. | The menu's Install tracker, with mode 0700, for a tracker ng ships, by the rule below. Otherwise the user. |
| `trackers/<tracker>/<name>.toml` | Optional. Default settings for the tracker in that folder, used when no repo defines the same prefix. `ng start` reads only its prefix, and hands the file to the script unread. | The user. |

Outside `~/.config/ng/`, ng keeps its state in `~/.local/state/ng/`, which only ng writes: the sizes the user dragged the screen's panels to in `state.json`, lock files in `locks/`, in `runners/<hub>.json` which agents `ng run` has not woken for their message yet and why, in `seen/<hub>.json` how and when it saw agents with an open message stand, such as stopped or blocked, in `stopped/<name>.json` that the user stopped the worker of that name, and in `logs/<label>.log` what the LaunchAgent's `ng run` prints.
None of them is a setting: each is mode 0600 in a 0700 directory, and `ng setup` never reads or writes them, except that it takes the lock of a repo's mirror while it makes or fetches it, looks at the lock that says whether `ng run` runs, and makes the log.
`state.json` holds the sizes as `screen.lists_width`, `screen.orchestrators_height` and `screen.others_height`; 0 or a missing key means ng's own size.
A `state.json` ng cannot read as JSON is read as no sizes, and the next drag writes it whole.

## ng run and its LaunchAgent

`ng run` wakes each agent that another agent sent a message, and starts, stops, restarts, removes and reads workers as their orchestrators ask, and lists the tickets under an orchestrator's own. It has no setting.
A message still open after 15 minutes wakes its receiver once more, and after 15 more minutes in which `ng run` was looking its sender and the orchestrator are told, in their `ng_inbox`.
One whose receiver could not be woken again, as when it is stopped or blocked, is reported 30 minutes after it was sent.
While ng cannot tell how the receiver stands, or fails to wake it, the report waits until it saw that for 15 minutes in all.
Text typed to an agent and not sent is never sent by ng.
On Claude Code ng sets it aside once the agent is not working, sends its own line, and the text comes back.
On OpenCode, while Claude Code draws full screen, and where else that is not safe, the message waits until the text is sent or cleared.
For this ng writes `.claude/keybindings.json` in the home of each new Claude Code agent, in place of one its image holds.
It binds `ctrl-]` to setting text aside.
`ng setup` installs a LaunchAgent, a file macOS's launchd reads, which starts `ng run` at login and again when it dies.
It is the one thing `ng setup` installs, and installing it needs no password.

- Its file is `~/Library/LaunchAgents/com.northgain.ng.plist`. ng writes it whole: an edit makes the check `outdated`, and the next `ng setup` writes it again. macOS may show a notice that a background item was added.
- What its `ng run` prints is kept in `~/.local/state/ng/logs/com.northgain.ng.log`, mode 0600.
- It runs the ng that `ng setup` was run with, from that ng's path. Move ng, and run `ng setup` again from its new place.
- Once `ng update`, or any other new ng, replaces that program, `ng run` ends within seconds and launchd starts the new one.
- launchd starts `ng run` at most once a minute, so one that dies again within a minute of its start is back a minute after that start.
- An `ng run` stopped on purpose, which exits 0, stays stopped until the next login. The `ng run` check is then `broken`, and `ng setup` starts it again.
- It has its own PATH: `/opt/homebrew/bin`, `/usr/local/bin`, `~/.docker/bin` and macOS's own folders, with the folder `docker` was found in first when it is none of these. That folder stays as it is while `docker` is still in it, whatever the PATH of the terminal `ng setup` runs in. It gets no other variable of the user's terminal, so it uses the Docker that `docker context use` picked, not one named by `DOCKER_HOST`.
- An `ng run` the user starts in a terminal counts as running, and the LaunchAgent's own takes over within a minute of it ending.

The `ng run` check is `missing` with no file, `outdated` when the file is not as this ng writes it, and `broken` when launchd has not loaded it or `ng run` does not run, each with the fix `ng setup`.
It is `broken` with no fix when this run of `ng setup` could not install or start it, and its detail says why: launchctl's own words, or the log to read. When macOS refuses it, have the user look in System Settings, under Login Items, for an item that is turned off, and run `ng setup` in a terminal on the Mac's own desktop, not over SSH.
It is also `broken` for an ng started with `go run`, whose program Go does not keep. Its fix builds ng to a path of the user's choice and runs `setup` from there.

A build of ng that is no release has a LaunchAgent of its own, `com.northgain.ng.<hash>`, named by a hash of its program's path, so a build made again in the same place keeps it.
`ng hub stop` on that build removes it, with its log.
`ng hub status` lists those other builds left, each with the program it runs and the commands that remove it. ng never removes another build's.
A build made over an installed release, in the same place, is run by the release's LaunchAgent, so `ng hub status` on that build lists `com.northgain.ng` too.
Run `ng hub stop` on a build before its folder goes, above all in a shared folder such as `/tmp`, which macOS can also clear at a restart. The LaunchAgent would outlive the build, and run whatever another user of the Mac puts at that path next. Once the build is gone, `ng hub status` of any other ng prints the commands that remove it.

`orchestrator` and `worker` are the kinds built into ng, and the only ones ng ships.
`ng setup` writes no kind file.
The built-in `worker` prompt asks it to write code for one ticket or one named task.
The built-in `orchestrator` prompt asks it to split a piece of work among workers and write no code itself.
Through the hub an orchestrator starts, stops, restarts, removes and reads its own workers, and they reach one another.
An orchestrator started on a ticket can also list the tickets under it, which runs the tracker's `children` command on this Mac.
A worker the user stopped, with `ng stop` or on the screen, stays stopped: its orchestrator is refused and told to ask the user, until the user starts the worker or the orchestrator says the user agreed.
An orchestrator's start is also refused while `agents.max_workers` workers run.
With `agents.approve_requests` on, what it asks to start, stop, restart or remove waits for the user, who answers with `ng approve`, `ng decline` or `A` on the screen.
`ng run` on this Mac carries out what it asks, so none of that works while `ng run` is down.
`ng start <kind> <target>` takes a kind that is one of these, whose name is up to 31 lowercase letters, digits and dashes starting with a letter:

- `orchestrator` or `worker`, built into ng;
- a directory under `~/.config/ng/agents/` on this Mac;
- for an agent with a main repo, a kind whose `agent.toml` or `prompt.md` is in one of that repo's folders listed below.

A kind found nowhere stops the start before anything is made, naming every folder ng looked in and the kinds on this Mac and built into ng.

`ng start <ticket>`, with no kind, asks the ticket's tracker for its children with `children`, and starts an `orchestrator` when one of its direct children is open and a `worker` when none is.
It says which it picked and why before it starts, such as `ng-190 has 17 open child tickets, so this starts an orchestrator. To start a worker instead: ng start worker ng-190`, and `--json` gives the kind and `"picked": {"open_children": 17}`.
A ticket that already has an agent starts that agent again, whatever its kind, and nothing is asked.
Children that cannot be read start nothing, and ng says to name the kind; for a script ng shipped that is outdated, to update it with `ng setup`, then Install tracker, and for one the user edited or ng does not ship, to add `children` to it.
A name with no kind, such as `ng start notes`, is misuse, saying a name needs its kind; a ticket's shape whose prefix no tracker file defines is refused with the same words.
The screen's `N` form picks the kind the same way once a ticket is typed and the cursor leaves it, says why under the Kind line, and never changes a kind the user picked.

A new agent on a ticket begins its work at once, whatever its kind.
One the user starts on a name waits until the user types to it, and an agent whose harness came up before waits too when it is started again.
So does a worker an orchestrator asked for whose harness never came up, when the user starts it, since that start does not hold the orchestrator's instruction; ng warns of it.
An agent knows its ticket only from its prompt, so a `prompt.md` of your own for a kind used on tickets must hold the `.Ticket` placeholders.

An older ng wrote `agents/worker/agent.toml` and `agents/worker/prompt.md`. ng holds the hash of every text it ever wrote for each, so it knows a copy the user never edited.
`ng setup` removes such a copy, says `removed` and the path on its check, and `ng setup --check` reports it as `outdated` with the fix `ng setup`, and changes nothing.
A copy the user edited is theirs: `ng setup` keeps it, and `ng start` uses it. A link is the user's too, and is kept. A link to nothing, or a directory in the file's place, makes its check `broken`. `ng setup` checks no other kind file.

Install tracker writes a file of a tracker ng ships that is missing, with mode 0600, or 0700 for `ng-tracker` so it can run, and creates the directories above it with mode 0700. It replaces one an older ng wrote and the user never edited, keeping its mode, and never overwrites one the user edited. `ng setup` itself never writes or checks a tracker's files.

`agent.toml` is optional. It is TOML with one key, `description`, a string: what the kind is for.
It is read strictly: any other key, `description` in another letter case, a value of the wrong type, or text that is not TOML is refused, and `detail` says what is wrong.
`ng start` reads the nearest one when it first starts an agent's harness, and a bad one stops the start before anything is made, with `ng cannot use` and the file, in the repo or on this Mac. A repo's is corrected on its default branch, since ng reads it from there. One that a nearer copy hides is not checked. An edited `agents/worker/agent.toml` ng cannot read also makes its `ng setup` check `broken`.

`ng start` takes a kind's `agent.toml` and its `prompt.md` each from the first of these that has one, and says which prompt it took in a `Prompt from:` line.
In `--json` it is `prompt`: `from` is `app`, `root`, `mac` or `built-in`, `repo` names the repo for `app` and `root`, and `path` is the file's path from the repo's root, on this Mac, or among the files built into ng, such as `worker/prompt.md`.
`prompt` is left out when the start handed no harness a prompt.

1. `<app>/.ng/agents/<kind>/` in the agent's main repo, for an agent on a ticket, when the tracker file that defines the ticket's prefix is in that app's `.ng/`;
2. `.ng/agents/<kind>/` at the root of the agent's main repo;
3. `~/.config/ng/agents/<kind>/` on this Mac;
4. the files built into ng, for `orchestrator` and `worker`.

A repo's files are read from its mirror's default branch, after `ng start` fetched it, as tracker files are; where `ng` was run from does not matter.
A `prompt.md` larger than 64 KiB, an `agent.toml` larger than 4 KiB, or a mirror ng cannot read, stops the start before anything is made, and so does a prompt that fills to more than 256 KiB. A repo's `agent.toml`, `prompt.md` or `Dockerfile` that is a link stops the start too, naming it, even when a nearer copy hides it; a kind's folder that is itself a link is not looked in. An `agent.toml` or `prompt.md` on this Mac that links to nothing stops the start.
An agent's main repo is its ticket's, the one picked with `--main` or in the screen's form, or the only repo it clones.
An agent on a name that clones several with none picked, or none, has no main repo, so it starts at this Mac's file.
A kind none of them has a prompt for stops the start, saying to write this Mac's.
Each kind file is looked up on its own, so an app's prompt and this Mac's `Dockerfile` are used together.
`ng start` reads the prompt it takes as a Go template when it first starts an agent's harness: on a new agent, and on an agent whose harness never came up.
Its placeholders are `{{.Repos}}`, `{{.Ticket.ID}}`, `{{.Ticket.Title}}`, `{{.Ticket.Body}}`, `{{.Ticket.Repo}}` and `{{.Ticket.Closing}}`, listed in a `{{/* */}}` comment at the top of each prompt built into ng, which the agent never sees.
`.Ticket` is empty for an agent started on a name, so its placeholders go inside `{{if .Ticket}} ... {{end}}`.
A prompt may test its placeholders with `if`, `else`, `with`, `and`, `or`, `not`, `eq` and `ne`, and nothing else: one that loops with `range`, defines or calls a template, or calls any other function, such as `printf` or `len`, stops the start, since a repo's prompt is filled on the Mac.
`{{.Repos}}` is each repo the agent cloned and its folder, one to a line, and empty for an agent that cloned none.
`{{.Ticket.Repo}}` is the ticket's own repo, named by its host and path, and the rest what the tracker's `get` said.
A prompt with any other placeholder, a `.Ticket` placeholder outside `{{if .Ticket}}` on an agent started on a name, or a template error stops the start before anything is made, with `ng cannot fill the placeholders of` and where the prompt came from, what Go's template said, and the placeholders it may use.
An agent on a ticket whose harness never came up asks the tracker's `get` again, so its prompt holds the ticket as it stands, and runs `start` once it is ready, since its first start ended before the tracker was told. It asks only once nothing else stops the start. A start whose ticket's prefix no tracker file defines any more stops, and says to define it again or remove the agent; so does one whose ticket `get` now places in another repo than the one the agent cloned, naming both repos and saying to remove the agent.

A new agent clones the repos `default_repos` names, on a ticket or on a name, or every repo `config.toml` lists when the file has no `default_repos`. `default_repos = []` clones none.
`ng start --repo <repo>`, repeated for more, clones only those, each named by its last part, its path, its host and path, or its address. `--no-repo` clones none, and `--all-repos` every listed repo, whatever `default_repos` names. Only one of the three may be given.
A ticket's own repo is cloned whatever is picked. The screen's `N` form lists every listed repo, those `default_repos` picks ticked, and space ticks or unticks one.
A `default_repos` name that is no listed repo, or that fits more than one, stops a new agent whose start picks no repos, before anything is made, with `default_repos in config.toml:`, why and its fix. `--repo`, `--no-repo` or `--all-repos` gets round it. The screen's form shows it in red under the repos while they are ticked as they started, nothing ticked, and enter then shows the refusal on the agent's row; ticking a repo starts the agent. A stopped agent started again keeps its repos and never reads `default_repos`.
`ng start --main <repo>` picks the main repo of an agent on a name, named as `--repo` names one; it must be one the agent clones, and it is refused on a ticket, whose own repo is its main repo, and with `--no-repo`.
The screen's form shows `Main repo` for a name with two or more repos ticked, none until ←→ picks one of them.
It never shows it for a target shaped like a ticket, such as `web-2`, even one no tracker defines: `--main` picks a main repo for such a name.
Each repo is on its default branch, at the remote's latest commit, with no other local branch.
ng makes no branch, locally or on the remote: the agent makes its own, by the repo's rules.
One repo is cloned into `/home/agent/<agent>`. Several are each a folder of it, named for the repo, such as `/home/agent/<agent>/cli`, or for its host and path when two share a name.
The harness starts in the main repo's clone, or in `/home/agent/<agent>` when the agent has no main repo.
An agent keeps the repos it started with: a start that picks others is refused with `already exists with other repos`.
It keeps its main repo too, which its container's `ng.main` label records: a start that names another is refused with `already exists with another main repo`.
Repos on different servers cannot be in one agent, since it holds one server's git token: that start is refused with `One agent cannot clone both`, and `--repo` picks those of one server.
A mirror that is missing or broken stops the start before anything is made, with the fix `ng setup`. One that cannot be fetched only warns.

An agent that clones a repo commits with the `git.name` and `git.email` of `config.toml`.
For either one the file leaves out, or sets to `""` or only blank space, it takes this Mac's git name or email: `user.name` or `user.email` of the global git config, `~/.gitconfig`, and of any file it includes.
ng reads this Mac's git config only when `config.toml` lacks one of the two, and never writes it.
It reads it outside any repo, so an `includeIf` that matches a repo or a branch does not count, whatever folder `ng start` runs in.
A start of such an agent that gets no name or no email from either stops before anything is made, with `for the agent to commit with: neither config.toml's [git] nor git on this Mac sets`, what is missing, and as the fix the `git config --global` command that sets it, or the key to set under `[git]` in `config.toml`.
So does one whose name or email from this Mac's git holds a control character, with `with a control character` and the same fix.
Every start of the agent sets them again in its own global git config, `/home/agent/.gitconfig`, after the sandbox is sealed, shown as `Setting git to commit as` the name and email.
So an agent made before ng did this gets them at its next start, and a name or email the agent set in its own global git config is replaced; one it set in its clone's own config still wins.
A start that cannot set them only warns, with `may not commit as`, and the next start tries again.
For an agent that clones no repo, ng neither reads nor sets them.

`ng setup` does not look at a kind's `Dockerfile`.
When `ng start` creates a new agent, it takes the kind's `Dockerfile` from the first of the same places as `agent.toml` and `prompt.md` that has one: the app's folder, the repo root's, then this Mac's. ng has none built in. An agent with no main repo sees only this Mac's.
It then builds the image `ng-kind-<kind>:<hash>` and makes the agent's container from it. A kind without one runs on `ng-base`.
The `Dockerfile` never names ng. Its first instruction must be `ARG BASE`, which may carry a default such as `ARG BASE=golang:1.25` for a build outside ng, and its second exactly `FROM ${BASE}` or `FROM $BASE`, with no stage name or flag. Blank lines and `#` lines may come before or between them. Anything else stops the start before anything is made, with `ng cannot use`, the file in the repo or on this Mac, and the line it found. A repo's is corrected on its default branch.
A kind whose name ends in a dash cannot have a `Dockerfile`, because an image's name cannot end in one; its start stops the same way.
ng passes the exact `ng-base` tag of this ng as `BASE`, and the hash covers that tag and every file of the folder the `Dockerfile` is in, so an edit to any of them, `prompt.md` and `agent.toml` included, or a new ng builds a new image on the next new agent. An image that is there is not built again.
The build sees every file of that folder and of the folders in it, and nothing outside it, so `COPY tools/lint /usr/local/bin/` works for a `tools/lint` beside the `Dockerfile`. A file's execute bit is kept. Only the folder the `Dockerfile` came from counts: a `Dockerfile` in the repo's root cannot copy a file in an app's folder or on this Mac.
A repo's folder is read from its mirror's default branch, so a file kept in Git LFS is only its pointer. The folder may be of any size, but ng holds it in memory, so a large tool is better downloaded by the `Dockerfile`. A repo's `Dockerfile` itself is at most 64 KiB.
The `Dockerfile` is named exactly that. On this Mac one spelled `dockerfile` is refused; in a repo it is not seen, as any other name is not.
A link or a submodule in the folder stops the start before anything is made, naming it. On this Mac the kind's own `Dockerfile`, `prompt.md` and `agent.toml` may be links to files, and a `.DS_Store` or `.git` is left out.
An agent keeps the image it was made from. An edit reaches only agents created after it: to move an agent to it, run `ng rm <name>` and `ng start` again.
After a build, ng removes older `ng-kind-<kind>` images that no container was made from, whichever repo or folder they came from, and only warns when it cannot. So two repos that ship the same kind may build theirs again in turn.
ng trusts the `Dockerfile` fully, a repo's as much as this Mac's, and builds it without asking, at the user's own risk: whoever can push to a listed repo's default branch chooses what its agents run on. ng does not force its own boot script or user on the kind's image, so a `Dockerfile` that sets `ENTRYPOINT` or `USER` skips the firewall and keeps the boot capabilities, and one with a later `FROM` line leaves `ng-base` out of the image altogether.

A tracker settings file is TOML of at most 4 KiB. ng reads only its `prefix`, a lowercase letter followed by at most 20 lowercase letters and digits, such as `api`; every other key is the script's, and ng hands the script the whole file, as written, on its standard input.
A file with no `prefix`, a `prefix` that breaks that rule, or text that is not TOML is an error naming the file.
A tracker's folder and a settings file's name, without `.toml`, are up to 31 lowercase letters, digits and dashes starting with a letter; ng skips any other.
A repo's `.ng/trackers/<tracker>/<name>.toml`, at its root or in an app's `.ng/`, beats this Mac's file for the same prefix, and an app's beats the root's.
A prefix that two repos define, or two files at the level that wins, such as two apps of one repo or two files on this Mac, is refused, naming both files.

An app says which shared services it uses in its `app.toml`: `.ng/app.toml` at the root of a repo of one app, and `<app>/.ng/app.toml` in each app's folder otherwise.
It is optional, and is TOML of at most 4 KiB with a `[services.<name>]` table for each service, such as:

```toml
[services.redis-8]
url = "REDIS_URL"
prefix = "CACHE_PREFIX"
```

`<name>` is the service's: lowercase words joined by dashes, ending in its version, at most 40 characters.
Each key is a value the service gives, a letter then at most 63 letters, digits, `_` and `-`, and what it is set to is the environment variable the value goes in.
No variable is set twice in one file.
A table with no keys uses the service and maps none of its values.
It is read strictly: any other key, a key in another letter case, a value of the wrong type, or text that is not TOML is refused, and `detail` names the file and says what is wrong.
A new agent's start reads every `app.toml` of each repo the agent clones, from its mirror's default branch after fetching it.
An agent that already has its container is started again without reading any.
Each repo stands alone: two apps of one repo that put different values in one variable are refused, naming every file that sets it, and the same value of the same service is shared.
Two repos may put different values in one variable.
An `app.toml` ng cannot use, one that is a link, or a clash stops the start before anything is made, whichever cloned repo it is in, and one start reports every one.
It is corrected on the repo's default branch; until then, `--repo` can leave out any repo but the ticket's own.
ng leaves out an `app.toml` below a folder of dependencies (`node_modules`, `vendor`, `bower_components`, `__pycache__`) or a hidden folder other than `.ng`.
A `.ng` folder that is itself a link is not looked in.
`ng start` only checks these tables today: it starts none of the services and sets none of the variables.
`ng check` does not read `app.toml`.

A tracker's script is any program, and ng holds it to this contract:

- ng runs `ng-tracker get <ticket>`, `ng-tracker start <ticket>` or `ng-tracker children <ticket>`, where `<ticket>` is the prefix, a dash and the ticket's number, such as `api-42`.
- Its standard input is the settings file that defined the prefix, exactly as written.
- It exits 0 when it did the work. Otherwise the first line it wrote to standard error is what the user sees.
- Each command is an event ng tells the tracker about, and what the script does about it is its own business.
  `start` says work on the ticket has begun. It prints nothing ng reads. It may run more than once for one ticket, as when an agent's harness stopped before it came up and a start begins it afresh, so a second run changes nothing the first did.
- `get` prints one JSON object and nothing else, holding these string keys, all required:
  `title`, which is not blank;
  `body`, which may be empty;
  `repo`, the https or ssh address of the repo the ticket's code is in, by the rules of `ng repo add <url>`'s address;
  `closing`, the text that closes the ticket when a merged pull request's body holds it, empty for a tracker that needs none.
  A `branch` key, which an older script prints, is ignored, whatever it holds.
  Any other key, or a reply that breaks these rules, is an error naming the script and the ticket.
- `children` prints one JSON object and nothing else, holding `children`, a list of every ticket under the ticket, at any depth, and `[]` when it has none. Each is an object holding these keys, all required:
  `ticket`, a ticket of the same prefix, or the https address of an item the tracker keeps elsewhere, such as an issue in another repo;
  `title`, a string that is not blank;
  `open`, `true` or `false`;
  `parent`, the ticket or address of the one it is directly under, which is the ticket itself or another in the list;
  `blockers`, a list of the tickets or addresses that block it, which may be outside the ticket.
  An address holds no credentials, space or control character. A ticket listed twice, the ticket itself, a parent not in the list, any other key, or a reply that breaks these rules, is an error naming the script and the ticket.

The `github-projects` tracker that ng ships treats a ticket's number as a GitHub issue's number, and reaches GitHub only through the user's `gh`.
Its settings, beside `prefix`, are top-level keys written on one line each:
`owner`, the user or organization that owns the GitHub Project, such as `"northgain"`;
`project`, the Project's number, such as `2`;
`repo`, the repo whose issues the tickets are, as owner and name, such as `"northgain/monorepo"`.
A missing or malformed key is an error naming it.
Its `get` prints the issue's title and body, the issue's repo as an https address, and `Closes <owner>/<repo>#<number>` as the closing text.
An issue moved to another repo is refused by both commands, because GitHub gives it a new number there.
Its `start` makes no branch: it adds the issue to the Project and sets its Status to `In Progress`, a name written in the script.
Its `children` lists the issue's sub-issues at any depth, each issue's dependencies as its blockers, an issue of `repo` as a ticket of the prefix and any other by its address, and fails when an issue has more than 100 sub-issues or one has more than 20 blockers, or when gh cannot see one of them, rather than list them in part.
A copy an older ng installed still links a branch named for the ticket on GitHub until Install tracker, in `ng setup`, replaces it; the menu shows such a copy as outdated.
Each `ng start` that runs the script of the ticket's tracker while it is outdated, to get the ticket or to tell the tracker work has begun, warns `the <tracker> tracker on this Mac is outdated`, with the tracker's folder and the fix `ng setup, then Install tracker`, and starts the agent all the same; `--json` gives the reason `Outdated`.
A copy the setup menu shows as edited is the user's, and never warned of.
When ng cannot look at the files of the trackers it ships, a start on a ticket warns `ng could not check whether the trackers it ships are outdated on this Mac`, with the reason `CheckFailed`, and starts the agent.
`start` needs `gh` logged in with the `project` scope, which `gh auth refresh -s project` adds.

ng never overwrites a `config.toml` that exists, and never rewrites it to make it read.
To add or remove a harness, ng rewrites only the `harnesses` line, keeping the file's mode, or adds the line above the first table when there is none. It sets the default harness the same way, through the `default_harness` line.
To add a repo, ng adds a blank line, `[[repos]]` and `url = "<url>"` at the end of the file, after a line end when the file has none.
It writes nothing when that would change any other setting, and then says which line, or which table, to add by hand.
A `config.toml` that is a link stays a link, and the file it points to is the one that changes.
The file ng writes sets `harnesses` to `[]`, `default_harness` to `""`, `default_model` of the `[harness.claude-code]` and `[harness.opencode]` tables and every key of the `[agents]` and `[brain]` tables to its default, except `agents.ready_seconds`, `agents.max_workers` and `agents.approve_requests`, and no other key. It lists no repo.
A setting with a sensible default, such as `agents.ready_seconds`, is left out of the file ng writes: ng uses its default when the key is missing, and the user's value when they add it.
ng does not check the mode of a file that exists.

## Keys of config.toml

The file is TOML and is read strictly.
A key not in this table, a known key in another letter case, a value of the wrong type, a value that breaks a rule in the table, or text that is not TOML makes the `Config` check `broken`, and `detail` says what is wrong.
A key written as `brain.repo` is the key `repo` inside the `[brain]` table, and `harness.<id>.default_model` is the key `default_model` inside the table `[harness.<id>]`, where `<id>` is `claude-code` or `opencode`.
`harness.<id>.env` may also be written as a table of its own, `[harness.<id>.env]`, holding one key for each variable.
`repos.url` is the key `url` inside each `[[repos]]` table. `repos` is an array of tables, one for each repo, so `repos = [...]` makes the `Config` check `broken`.
A `[harness.<id>]` table for any other ID makes the `Config` check `broken`, and `detail` names the line of the table and the harnesses ng has.
A key the file leaves out keeps its default, also inside a `[harness.<id>]` table.
ng checks the value of a `brain`, `agents`, `git` or `harness` key by the rules in the table.
An entry of `harnesses` that ng has no harness for makes that harness's check `broken`, and `detail` names the harnesses ng has.
The old `harness` key is not known, so a file that still has it makes the `Config` check `broken`.
Do not tell the user any other value is valid or invalid.

<!-- keys:start -->
| Key | Type | Meaning |
| --- | --- | --- |
| `harnesses` | slice | The IDs of the harnesses ng runs agents with, such as `["claude-code"]`. ng supports `claude-code` and `opencode`. `[]` means none is added. `ng setup` adds one when the user picks it, `ng harness add` adds the one it names, and `ng harness rm` takes out the one it names. Top level, not inside a table. |
| `default_harness` | string | The ID of the default harness. Default `""`, which means none. `ng harness add` sets it when it is empty, `ng harness default` sets it to the harness it names, and `ng harness rm` empties it when it removes that harness. `ng start` uses it when `--harness` is not given. A value that is not an added harness ng supports is read, and makes the `Default` check `broken` when a harness is added. Top level, not inside a table. |
| `default_repos` | slice | The repos a new agent clones when `ng start` is given none of `--repo`, `--no-repo` and `--all-repos`, and those the screen's form starts with ticked, such as `["cli"]`. Each is named as `--repo` names it: its last part, its path, its host and path, or its address. No default, and ng does not write it into the file: left out, a new agent clones every listed repo. `[]` means none. A name that is no listed repo, or that fits more than one, stops a new agent whose start picks no repos, before anything is made. The `Config` check does not check the names; only `ng start` and the screen's form do. A ticket's own repo is cloned whatever it says. Top level, not inside a table, so it goes above the first table. |
| `harness.<id>.default_model` | string | The model a new agent of that harness starts with when `ng start` is not given `--model`. Default `sonnet` for `claude-code` and `""` for `opencode`. `""` means the harness's own default. Otherwise it starts with a letter or digit and holds only letters, digits and `. _ : / @ [ ] -`. |
| `harness.<id>.args` | slice | Arguments passed to every agent's harness after the flags ng passes it, each a string, such as `["--disallowedTools", "Bash"]`. No default, and ng does not write it into the file: left out, the harness gets only ng's flags. An argument must not hold a NUL character. For `claude-code`, `--disallowedTools` with a rule for `Bash`, `Edit` or `Read`, such as `Bash(git push *)`, also brings back its prompt before an `rm` it cannot check, which can stop an agent until someone answers. So do args that start it in plan mode, or that bring a `PermissionRequest` hook, an ask rule for one of those tools, or `blockReadsOutsideWorkingDirectories`. It reaches each harness ng starts after the edit, on a new agent or a stopped one started again; a harness that already runs keeps what it started with. |
| `harness.<id>.env` | map | Environment variables set in every agent's harness, a table of strings by name, such as `env = { SOME_VAR = "1" }`. No default, and ng does not write it into the file. A name starts with a letter or `_` and holds only letters, digits and `_`, and a value must not hold a NUL character. It holds no secret: logins stay in the Keychain, and `ng start` refuses a name a login of the harness, the gh token or the hub token travels in, such as `CLAUDE_CODE_OAUTH_TOKEN`, `GH_TOKEN` or `NG_HUB_TOKEN`, and `NG_HUB`, which says where the hub is, before it changes anything. The `Config` check does not refuse such a name; only `ng start` does. Any other variable is set as written, also one the harness relies on to find the files ng wrote, such as `HOME`, and a harness that cannot find them may never say it is up, so the start fails after `agents.ready_seconds`. For `claude-code`, ng sets `CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS=1` there, so an `rm` it cannot check never waits for an answer; the same name in `env` replaces it. `DISABLE_UPDATES`, `CLAUDE_CODE_DISABLE_FEEDBACK_SURVEY` and `CLAUDE_CODE_TMUX_TRUECOLOR` are set in Claude Code's own settings file, which wins over `env`. It reaches each harness ng starts after the edit, as `args` does. |
| `agents.memory` | string | The most memory a new agent's container may use. Default `4g`. A whole number, 1 or more, followed by `m` or `g`. |
| `agents.pids` | int | The most processes a new agent's container may run. Default 1024. 1 or more. |
| `agents.ready_seconds` | int | How many seconds `ng start` waits for the harness to say it is up before it fails. Default 120, and ng does not write it into the file. 1 or more. |
| `agents.max_workers` | int | How many workers may run at once on this Mac before an orchestrator's start of one is refused. Default 6, and ng does not write it into the file. 1 or more. Every running agent of the kind `worker` counts, also those the user started, and so does one an orchestrator is starting. Orchestrators and agents of other kinds do not count. It never stops a worker, and never refuses the user's own start. It is read at each start. The top bar of the screen shows the workers that run against it, such as `cap 3/6`, and follows an edit within seconds. A worker being started is in that count once its container runs, though it takes a place under the limit before that. |
| `agents.approve_requests` | bool | Whether each request of an orchestrator to start, stop, restart or remove a worker waits for the user's yes. Default false, and ng does not write it into the file. Reading a worker or listing tickets never waits, and nothing the user does themselves does. A waiting request shows on the orchestrator's row on the screen, where `A` opens it, and below the orchestrator in `ng ls`, with its ID. `ng approve [id]` shows what it would do and asks, or takes `--yes`, and `ng decline [id]` says no. With no ID they answer the only one that waits, and with more than one they list them and change nothing. The orchestrator is told which, and what came of it. A request no one answers is closed 24 hours after it was last asked for. What refuses a request without the setting still does after the yes, and so does work to be lost, or a start's choices, that changed since the user read them, or a worker started again since. `ng run` reads the setting as it takes each request: one that waits already goes on waiting when it is turned off, and one under way goes on when it is turned on. While ng cannot read `config.toml` such requests are refused, and the log of `ng run` says why. |
| `brain.repo` | string | The address ng clones the brain from. Default `https://github.com/northgain/brain.git`. A URL, an ssh address such as `git@host:team/brain.git`, or an absolute path. It must not hold a password or token; an ssh address may name its user. |
| `brain.dir` | string | Where the clone of the brain lives on this Mac. Default `~/.local/share/ng/brain`. An absolute path, or one that starts with `~/`. |
| `brain.fetch_minutes` | int | Reserved for how often a command fetches the brain. Default 5. 1 or more. ng checks it and does not use it yet. |
| `brain.fade_min_days` | int | Reserved for how many days a card at score 1 lasts unchecked. Default 90. Not negative, and not greater than `brain.fade_max_days`. ng checks it and does not use it yet. |
| `brain.fade_max_days` | int | Reserved for how many days a card at score 10 lasts unchecked. Default 730. Not less than `brain.fade_min_days`. ng checks it and does not use it yet. |
| `git.name` | string | The name an agent that clones a repo commits with. No default, and ng does not write it into the file: left out, `""` or only blank space, the agent takes `user.name` from this Mac's global git config. One line, with no control characters or characters that turn text around. |
| `git.email` | string | The email an agent that clones a repo commits with. No default, and ng does not write it into the file: left out, `""` or only blank space, the agent takes `user.email` from this Mac's global git config. One line, with no control characters or characters that turn text around. |
| `repos.url` | string | The https or ssh address of one repo agents work on, in its own `[[repos]]` table. No default: the file ng writes lists no repo. `ng repo add` adds one. The rules are those of `ng repo add <url>`'s address. A repo listed twice, by any of its addresses, is one repo. |
<!-- keys:end -->

What ng does not do yet:

- No command writes a key other than `harnesses`, `default_harness` and `repos.url`. To set one, the user edits the file.
- No command removes a repo. To remove one, the user deletes its `[[repos]]` table, and its mirror under `~/.cache/ng/repos` if they want the space back.
  An agent that cloned the repo cannot start again without the mirror, so delete the mirror only once every such agent is removed.

## Changing a setting

1. Run `ng setup --check --json` and confirm `Config` is `ok` or see why it is not.
2. Confirm the key is in the table above. If it is not, stop: ng has no such setting.
3. Show the user the exact line to add or change in `~/.config/ng/config.toml`, and let them make the edit or approve it.
4. Run `ng setup --check --json` again and confirm `Config` is `ok`.
