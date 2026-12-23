// Command fakemodel answers a harness as a model would, inside an agent, once the test lets it.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

// letGo is the file whose making lets the model answer, and which the answer removes.
const letGo = "/tmp/answer"

type request struct {
	Tools    []struct{ Name string }
	Messages []struct{ Content json.RawMessage }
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
	last := string(asked.Messages[len(asked.Messages)-1].Content)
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
	tool := ""
	for _, offered := range asked.Tools {
		if offered.Name == "AskUserQuestion" || offered.Name == "question" {
			tool = offered.Name
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	send(w, "message_start", `"message":{"id":"m","type":"message","role":"assistant","model":"fake","content":[],"stop_reason":null,"usage":{"input_tokens":1,"output_tokens":1}}`)
	stop := "end_turn"
	if tool != "" && strings.Contains(last, "please ask") && !strings.Contains(last, "tool_result") {
		stop = "tool_use"
		question, _ := json.Marshal(`{"questions":[{"question":"Tea or coffee?","header":"Drink","multiSelect":false,"options":[{"label":"Tea","description":"Hot"},{"label":"Coffee","description":"Hotter"}]}]}`)
		send(w, "content_block_start", `"index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"`+tool+`","input":{}}`)
		send(w, "content_block_delta", `"index":0,"delta":{"type":"input_json_delta","partial_json":`+string(question)+`}`)
	} else {
		send(w, "content_block_start", `"index":0,"content_block":{"type":"text","text":""}`)
		send(w, "content_block_delta", `"index":0,"delta":{"type":"text_delta","text":"All finished."}`)
	}
	send(w, "content_block_stop", `"index":0`)
	send(w, "message_delta", `"delta":{"stop_reason":"`+stop+`"},"usage":{"output_tokens":1}`)
	send(w, "message_stop", "")
}

func send(w io.Writer, event, fields string) {
	if fields != "" {
		fields = "," + fields
	}
	fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q%s}\n\n", event, event, fields)
}
