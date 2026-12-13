package repository

import (
	"net/http"
	"testing"
)

func TestRustForwarderTarget(t *testing.T) {
	t.Setenv("CODEX_RUST_FORWARDER_URL", "http://172.19.0.1:18090")
	t.Setenv("CODEX_RUST_FORWARDER_ACCOUNT_IDS", "2,22, 39")

	req, _ := http.NewRequest(http.MethodPost, "https://chatgpt.com/backend-api/codex/responses", nil)
	if _, ok := rustForwarderTarget(req, 22); !ok {
		t.Fatal("listed account should route via forwarder")
	}
	if _, ok := rustForwarderTarget(req, 62); ok {
		t.Fatal("unlisted account must not route via forwarder")
	}
	other, _ := http.NewRequest(http.MethodGet, "https://api.openai.com/v1/models", nil)
	if _, ok := rustForwarderTarget(other, 22); ok {
		t.Fatal("non-chatgpt host must not route via forwarder")
	}
}

func TestRustForwarderTargetDisabled(t *testing.T) {
	t.Setenv("CODEX_RUST_FORWARDER_URL", "")
	t.Setenv("CODEX_RUST_FORWARDER_ACCOUNT_IDS", "2")
	req, _ := http.NewRequest(http.MethodPost, "https://chatgpt.com/backend-api/codex/responses", nil)
	if _, ok := rustForwarderTarget(req, 2); ok {
		t.Fatal("empty forwarder URL must disable routing")
	}
}
