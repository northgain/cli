package hub

import (
	"strings"
	"testing"
)

func TestPing_AHubWhoseStoreAnswersAnswers(t *testing.T) {
	hub := newTestHub(t, Hub.tools)

	if err := Ping(t.Context(), strings.TrimPrefix(hub.url, "http://")); err != nil {
		t.Errorf("Ping() = %v, want the hub to answer", err)
	}
}

func TestPing_AHubWhoseStoreFailsDoesNotAnswer(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	if err := hub.store.Close(); err != nil {
		t.Fatal(err)
	}

	if err := Ping(t.Context(), strings.TrimPrefix(hub.url, "http://")); err == nil {
		t.Error("Ping() = nil, want an error, as the hub cannot say whose a token is")
	}
}

func TestPing_NoHubDoesNotAnswer(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	address := strings.TrimPrefix(hub.url, "http://")
	if err := hub.stop(); err != nil {
		t.Fatal(err)
	}

	if err := Ping(t.Context(), address); err == nil {
		t.Error("Ping() = nil, want an error, as nothing listens")
	}
}
