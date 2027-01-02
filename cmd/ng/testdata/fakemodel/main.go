// Command fakemodel answers a harness as a model would, inside an agent, once the test lets it.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// letGo is the file whose making lets the model answer, and which the answer removes.
const letGo = "/tmp/answer"

// firstTask is the instruction an orchestrator on the fake model gives its worker.
const firstTask = "please list your team"

type request struct {
	Tools    []struct{ Name string }
	Messages []message
}

type message struct {
	Role    string
	Content json.RawMessage
}

func main() {
	var failed atomic.Bool
	server := http.Server{Addr: "127.0.0.1:8099", ReadHeaderTimeout: time.Minute, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer(w, r, &failed)
	})}
	fmt.Fprintln(os.Stderr, server.ListenAndServe())
	os.Exit(1)
}

func answer(w http.ResponseWriter, r *http.Request, failed *atomic.Bool) {
	var asked request
	body, err := io.ReadAll(r.Body)
	if err != nil || !strings.HasSuffix(r.URL.Path, "/messages") || json.Unmarshal(body, &asked) != nil || len(asked.Messages) == 0 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	said := sinceAnswer(asked.Messages)
	// An opening sends the model to the instruction its system prompt holds. One in a log the model read is another agent's.
	if !strings.Contains(said, "tool_result") && strings.Contains(said, "Begin the task your instructions give you") && strings.Contains(string(body), firstTask) {
		said = firstTask
	}
	// A request with no tools is the harness's own, such as for a title.
	if len(asked.Tools) > 0 {
		fails := strings.Contains(string(body), "please fail")
		// A harness tries a failed request again, and the test lets each turn go only once.
		for !(fails && failed.Load()) && os.Remove(letGo) != nil {
			time.Sleep(20 * time.Millisecond)
		}
		if fails {
			failed.Store(true)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"type":"error","error":{"type":"invalid_request_error","message":"the model is out of tea"}}`)
			return
		}
	}
	tool, input := pick(asked, said)
	// A harness can take two answers of one ID for one answer, so each turn of a conversation has its own.
	turn := strconv.Itoa(len(asked.Messages))
	w.Header().Set("Content-Type", "text/event-stream")
	send(w, "message_start", `"message":{"id":"msg_`+turn+`","type":"message","role":"assistant","model":"fake","content":[],"stop_reason":null,"usage":{"input_tokens":1,"output_tokens":1}}`)
	stop := "end_turn"
	if tool != "" {
		stop = "tool_use"
		partial, _ := json.Marshal(input)
		send(w, "content_block_start", `"index":0,"content_block":{"type":"tool_use","id":"toolu_`+turn+`","name":"`+tool+`","input":{}}`)
		send(w, "content_block_delta", `"index":0,"delta":{"type":"input_json_delta","partial_json":`+string(partial)+`}`)
	} else {
		send(w, "content_block_start", `"index":0,"content_block":{"type":"text","text":""}`)
		send(w, "content_block_delta", `"index":0,"delta":{"type":"text_delta","text":"All finished."}`)
	}
	send(w, "content_block_stop", `"index":0`)
	send(w, "message_delta", `"delta":{"stop_reason":"`+stop+`"},"usage":{"output_tokens":1}`)
	send(w, "message_stop", "")
}

// sinceAnswer is all the harness sent after the model last answered. It may split one prompt into several messages.
func sinceAnswer(messages []message) string {
	var sent strings.Builder
	for _, m := range messages {
		if m.Role == "assistant" {
			sent.Reset()
			continue
		}
		sent.Write(m.Content)
	}
	return sent.String()
}

type call struct{ told, tool, input string }

// calls are the tools the model calls when it is told to, each by the end of its name, since a harness may put its server's name first.
var calls = []call{
	{"please ask", "AskUserQuestion", question},
	{"please ask", "question", question},
	{firstTask, "ng_siblings", "{}"},
	{"Read it with ng_inbox", "ng_inbox", "{}"},
}

const question = `{"questions":[{"question":"Tea or coffee?","header":"Drink","multiSelect":false,"options":[{"label":"Tea","description":"Hot"},{"label":"Coffee","description":"Hotter"}]}]}`

// requests matches the prompt that has the model start, stop or read a worker.
var requests = regexp.MustCompile(`please (start|stop|read) ([a-z0-9-]+)( on ([a-z-]+))?`)

var sweeps = regexp.MustCompile(`please (sweep|delegate) ([a-z]+)`)

// removals hold an rm a harness may say it could not check. Each leaves /tmp/swept once it ran.
var removals = map[string]string{
	"script":  `sh -c 'clean() { rm -rf "$1"; }; clean /tmp/unswept; touch /tmp/swept'`,
	"misread": "rm -rf /tmp/unswept; touch /tmp/swept\ncat <<EOF\n${unset:-it's}\nEOF",
}

// pick calls nothing once the tool has answered, or when the harness does not offer it.
func pick(asked request, said string) (tool, input string) {
	if strings.Contains(said, "tool_result") {
		return "", ""
	}
	calls := calls
	if found := requests.FindStringSubmatch(said); found != nil {
		input := `{"worker":"` + found[2] + `"}`
		tool := "ng_request_" + found[1]
		switch found[1] {
		case "start":
			input = `{"worker":"` + found[2] + `","harness":"` + found[4] + `","repos":[],"instruction":"` + firstTask + `"}`
		case "read":
			tool = "ng_logs"
		}
		calls = append(slices.Clone(calls), call{found[0], tool, input})
	}
	if found := sweeps.FindStringSubmatch(said); found != nil {
		command, _ := json.Marshal(map[string]string{"command": removals[found[2]]}) // a map of strings always marshals
		told, inputStart := found[0], `{"description":"Sweep","prompt":"please sweep `+found[2]+`",`
		if found[1] == "sweep" {
			calls = append(slices.Clone(calls), call{told, "Bash", string(command)}, call{told, "shell", string(command)})
		} else {
			calls = append(slices.Clone(calls), call{told, "Agent", inputStart + `"subagent_type":"general-purpose"}`}, call{told, "subagent", inputStart + `"agent":"general"}`})
		}
	}
	for _, c := range calls {
		for _, offered := range asked.Tools {
			if strings.Contains(said, c.told) && strings.HasSuffix(offered.Name, c.tool) {
				return offered.Name, c.input
			}
		}
	}
	return "", ""
}

func send(w io.Writer, event, fields string) {
	if fields != "" {
		fields = "," + fields
	}
	fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q%s}\n\n", event, event, fields)
}
