package machine

import (
	"strconv"
	"testing"
)

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		name, text string
		want       FailureClass
		retryable  bool
	}{
		{"auth api key", "Invalid API key · Please run /login", FailureAuth, false},
		{"auth oauth expired", "OAuth token has expired. authentication_error", FailureAuth, false},
		{"auth 401", "unexpected status 401 Unauthorized: Missing bearer or basic authentication in header", FailureAuth, false},
		{"auth provider error", "Error: ProviderAuthError: authentication failed", FailureAuth, false},
		{"auth not logged in", "Not logged in · Please run /login", FailureAuth, false},
		{"auth credential unverified virtual key", "agent session start: agent: credential_unverified: the agent runtime did not complete a credential verification request: virtual key is required. Provide a virtual key via the x-bf-vk header.", FailureAuth, false},
		{"auth credential unverified sentence", "The agent could not confirm its credential before the first turn: boom.", FailureAuth, false},
		{"auth credential refused could not be confirmed", "The agent's credential was refused or could not be confirmed: virtual key is required. Provide a virtual key via the x-bf-vk header.", FailureAuth, false},
		{"unknown deployment could not be confirmed", "The agent returned an error: the deployment could not be confirmed.", FailureUnknown, true},
		{"credential unverified with network cause", "agent session start: agent: credential_unverified: the agent runtime did not complete a credential verification request: connection refused", FailureTransient, true},
		{"cli version refused", "OpenCode 1.18.29 is not supported; install OpenCode 2.x, published on npm as @opencode/cli", FailureCLIVersion, false},
		{"cli no version", "the opencode command reported no version that can be read: usage: opencode", FailureCLIVersion, false},
		{"cli missing", "agent command not found: exec: \"foo\": executable file not found in $PATH", FailureCLIVersion, false},
		{"model unknown", "model not found: claude-sonnet-9", FailureModel, false},
		{"model none configured", "Error: no model configured", FailureModel, false},
		{"model none available", "No models available. Set an API key first.", FailureModel, false},
		{"limit wins over auth", "credential_unverified: You've hit your 5-hour limit · resets 1:10am (UTC) Invalid API key", FailureLimit, true},
		{"limit plain", "error: usage limit reached", FailureLimit, true},
		{"crash panic", "panic: runtime error: index out of range", FailureCrash, true},
		{"crash oom", "fatal error: out of memory", FailureCrash, true},
		{"transient timeout", "request failed: deadline exceeded", FailureTransient, true},
		{"transient reset", "connection reset by peer", FailureTransient, true},
		{"transient 503", "upstream returned 503 Service Unavailable", FailureTransient, true},
		{"unknown prose", "the linter reported 3 errors", FailureUnknown, true},
		{"unknown empty", "", FailureUnknown, true},
		{"generic exec without agent prefix", "exec: \"git\": executable file not found in $PATH", FailureUnknown, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Classify(c.text); got != c.want {
				t.Errorf("Classify = %q, want %q", got, c.want)
			}
			if got := Retryable(c.want); got != c.retryable {
				t.Errorf("Retryable(%q) = %v, want %v", c.want, got, c.retryable)
			}
		})
	}
}

func TestFixNamesAnActionForNonRetryableOnly(t *testing.T) {
	for _, c := range []FailureClass{FailureAuth, FailureCLIVersion, FailureModel} {
		if Fix(c) == "" {
			t.Errorf("Fix(%q) is empty, want a one-line fix", c)
		}
	}
	for _, c := range []FailureClass{FailureLimit, FailureCrash, FailureTransient, FailureUnknown} {
		if Fix(c) != "" {
			t.Errorf("Fix(%q) = %q, want empty for a retryable class", c, Fix(c))
		}
	}
}

// Classify and IsUnusable share the refused-credential wording: a pure
// refusal is auth and blocks, while a limit or a crash/transient cause
// keeps its own behaviour in both checks.
func TestCredentialWordingAgreesAcrossChecks(t *testing.T) {
	for _, c := range []struct {
		name, text string
		class      FailureClass
		unusable   bool
	}{
		{"unverified virtual key", "agent session start: agent: credential_unverified: the agent runtime did not complete a credential verification request: virtual key is required. Provide a virtual key via the x-bf-vk header.", FailureAuth, true},
		{"limit wrapped", "credential_unverified: You've hit your 5-hour limit · resets 1:10am (UTC)", FailureLimit, false},
		{"crash named", "agent session start: agent: credential_unverified: the agent runtime did not complete a credential verification request: panic: runtime error: index out of range", FailureCrash, false},
		{"transient named", "agent session start: agent: credential_unverified: the agent runtime did not complete a credential verification request: connection refused", FailureTransient, false},
		{"refused transient named", "agent session start: agent: credential_unverified: the agent runtime refused its credential: connection reset by peer", FailureTransient, false},
		{"refused crash named", "agent session start: agent: credential_unverified: the agent runtime refused its credential: panic: runtime error: index out of range", FailureCrash, false},
		{"refused virtual key", "agent session start: agent: credential_unverified: the agent runtime refused its credential: virtual key is required. Provide a virtual key via the x-bf-vk header.", FailureAuth, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Classify(c.text); got != c.class {
				t.Errorf("Classify = %q, want %q", got, c.class)
			}
			line := `{"type":"result","is_error":true,"result":` + strconv.Quote(c.text) + `}`
			if _, got := IsUnusable("claude-code", line, false); got != c.unusable {
				t.Errorf("IsUnusable = %v, want %v", got, c.unusable)
			}
		})
	}
}

// Classify, IsUnusable and IsModelError agree on model wording: a pure
// model-availability message parks, while a crash or transient cause
// named alongside it keeps its retry behaviour in every check.
func TestModelWordingAgreesAcrossChecks(t *testing.T) {
	for _, c := range []struct {
		name, text string
		class      FailureClass
		unusable   bool
		modelError bool
	}{
		{"model none available", "No models available. Set an API key first.", FailureModel, true, false},
		{"model none configured", "Error: no model configured", FailureModel, true, false},
		{"model unknown", "model not found: claude-sonnet-9", FailureModel, false, true},
		{"model available with transient", "No models available. Set an API key first. connection refused", FailureTransient, false, false},
		{"model unknown with transient", "model not found: claude-sonnet-9: connection reset by peer", FailureTransient, false, false},
		{"model configured with 503", "Error: no model configured: upstream returned 503 Service Unavailable", FailureModel, true, false},
		{"model unknown with bare 503", "model not found: claude-sonnet-9: upstream returned 503", FailureModel, false, true},
		{"model unknown with bare 502", "unknown model foo: request failed with status 502", FailureModel, false, true},
		{"model configured with bare 504", "Error: no model configured (504)", FailureModel, true, false},
		{"model available with crash", "No models available. Set an API key first. panic: runtime error: index out of range", FailureCrash, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Classify(c.text); got != c.class {
				t.Errorf("Classify = %q, want %q", got, c.class)
			}
			line := `{"type":"result","is_error":true,"result":` + strconv.Quote(c.text) + `}`
			if _, got := IsUnusable("claude-code", line, false); got != c.unusable {
				t.Errorf("IsUnusable = %v, want %v", got, c.unusable)
			}
			if _, got := IsModelError("claude-code", line, false); got != c.modelError {
				t.Errorf("IsModelError = %v, want %v", got, c.modelError)
			}
		})
	}
}
