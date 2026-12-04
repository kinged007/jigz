package config

import (
	"strings"
	"testing"
)

func TestWorkMaxSessionsAndPartials(t *testing.T) {
	const head = "agents:\n  a: { runtime: pi }\nwork:\n  w:\n    managed: false\n    query_filter: x\n    agent: a\n"
	cfg, err := loadWithConfig(t, head+"    max_sessions: 4\n    partials: [prompts/partials/*.md, prompts/shared.md]\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	res := cfg.Resolve()["w"]
	if res.MaxSessions != 4 || len(res.Partials) != 2 || res.Partials[0] != "prompts/partials/*.md" {
		t.Errorf("resolved = %+v", res)
	}
	cases := []struct{ name, body, want string }{
		{"negative", "    max_sessions: -1\n", "work.w.max_sessions"},
		{"empty", "    partials: [\"\"]\n", "work.w.partials[0]"},
		{"outside prompts", "    partials: [partials/a.md]\n", "inside prompts/"},
		{"directory only", "    partials: [prompts/]\n", "inside prompts/"},
		{"absolute", "    partials: [/abs/a.md]\n", "inside prompts/"},
		{"parent", "    partials: [prompts/../a.md]\n", "\"..\""},
		{"quote", "    partials: ['prompts/a\"b.md']\n", "quotes"},
	}
	for _, c := range cases {
		if _, err := loadWithConfig(t, head+c.body, nil); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want it to contain %q", c.name, err, c.want)
		}
	}
}

// TestWorkAgentTiming loads the five agent timing keys, resolves custom
// values, and rejects bad ones with an error naming the key.
func TestWorkAgentTiming(t *testing.T) {
	const head = "agents:\n  a: { runtime: pi }\nwork:\n  w:\n    managed: false\n    query_filter: x\n    agent: a\n"
	cfg, err := loadWithConfig(t, head+
		"    turn_timeout_ms: 3600000\n"+
		"    read_timeout_ms: 120000\n"+
		"    stall_timeout_ms: 900000\n"+
		"    stop_grace_ms: 5000\n"+
		"    max_retry_backoff_ms: 120000\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	res := cfg.Resolve()["w"]
	if res.TurnTimeoutMS != 3600000 || res.ReadTimeoutMS != 120000 || res.StallTimeoutMS != 900000 ||
		res.StopGraceMS != 5000 || res.MaxRetryBackoffMS != 120000 {
		t.Errorf("resolved = %+v", res)
	}
	cases := []struct{ name, body, want string }{
		{"zero", "    stall_timeout_ms: 0\n", "work.w.stall_timeout_ms"},
		{"negative", "    turn_timeout_ms: -1\n", "work.w.turn_timeout_ms"},
		{"non-integer", "    read_timeout_ms: soon\n", "work.w.read_timeout_ms"},
		{"non-integer float", "    stop_grace_ms: 1.5\n", "work.w.stop_grace_ms"},
		{"misspelled", "    stal_timeout_ms: 300000\n", `unknown key "work.w.stal_timeout_ms"`},
	}
	for _, c := range cases {
		if _, err := loadWithConfig(t, head+c.body, nil); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want it to contain %q", c.name, err, c.want)
		}
	}
}
