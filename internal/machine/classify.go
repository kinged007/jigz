package machine

import "regexp"

// FailureClass names why one attempt failed. The first three are
// non-retryable: no retry fixes them, so the item is parked with a
// notice. The rest keep today's behaviour.
type FailureClass string

const (
	// FailureAuth is an unauthenticated agent: a missing, wrong or
	// expired credential.
	FailureAuth FailureClass = "agent-unauthenticated"
	// FailureCLIVersion is an agent CLI that cannot run: it is missing
	// or its version is refused.
	FailureCLIVersion FailureClass = "agent-cli-unusable"
	// FailureModel is a model that is unknown or not configured.
	FailureModel FailureClass = "missing-model"
	// FailureLimit is a usage limit with a reset time.
	FailureLimit FailureClass = "usage-limit"
	// FailureCrash is a crashed engine or agent process.
	FailureCrash FailureClass = "engine-crash"
	// FailureTransient is a temporary network or server failure.
	FailureTransient FailureClass = "transient-network"
	// FailureUnknown matches nothing and keeps today's retry behaviour.
	FailureUnknown FailureClass = "unknown"
)

// Retryable reports whether the class keeps today's retry path. Only the
// three non-retryable classes park the item.
func Retryable(c FailureClass) bool {
	switch c {
	case FailureAuth, FailureCLIVersion, FailureModel:
		return false
	}
	return true
}

// Fix is the one-line fix recorded with a non-retryable notice, empty
// for retryable classes.
func Fix(c FailureClass) string {
	switch c {
	case FailureAuth:
		return "log the agent back in (run /login), or fix the credential the error names"
	case FailureCLIVersion:
		return "upgrade the agent CLI to a supported version"
	case FailureModel:
		return "configure a valid model"
	}
	return ""
}

// BuiltinCLIVersion matches the Jigz-side wording of an agent CLI that
// cannot run: the version check refusing a release, or the command
// itself missing. It reuses no engine text on purpose: the version
// rules live in VersionProblem and the missing-command text in
// agent-exec. A bare "executable file not found" without the agent
// command prefix is a generic Go exec error and must not park.
var BuiltinCLIVersion = regexp.MustCompile(`(?i)agent command (?:not found|is empty)|no version that can be read|is not supported; install`)

// missingModelRe is the model-availability subset of BuiltinUnusable:
// an agent with no model to run, as opposed to a bad credential.
var missingModelRe = regexp.MustCompile(`(?i)no models? (?:selected|available|configured)|no default model|model (?:is )?(?:not configured|required)`)

// BuiltinCrash matches a crashed process. It stays narrow on purpose:
// an agent tool error mentioning a crash word must not park an item.
var BuiltinCrash = regexp.MustCompile(`(?i)\bpanic:|\bfatal error\b|segmentation fault|\bsegfault\b|out of memory|stack overflow|\bruntime error:`)

// BuiltinTransient matches a temporary network or server failure. A
// usage-limit message mentioning a retry never reaches it: the limit
// check runs first. It is the union of the network-cause and
// server-code signals below, kept so every caller sees the same
// wording; Classify, IsUnusable and IsModelError order the two
// signals around the model wording so a model error carrying a bare
// 502, 503 or 504 parks instead of retrying.
var BuiltinTransient = regexp.MustCompile(`(?i)timed? ?out|deadline exceeded|temporar\w+ (?:unavailable|failure|error)|connection (?:reset|refused|aborted|timed out)|network (?:unreachable|error|timed? ?out)|econnreset|econnrefused|etimedout|eai_again|socket hang up|\b50[234]\b|bad gateway|service unavailable`)

// transientNetworkRe matches a named network cause: a reset or refused
// connection, a timeout, or a DNS failure. It retries even when model
// wording names the same failure.
var transientNetworkRe = regexp.MustCompile(`(?i)timed? ?out|deadline exceeded|temporar\w+ (?:unavailable|failure|error)|connection (?:reset|refused|aborted|timed out)|network (?:unreachable|error|timed? ?out)|econnreset|econnrefused|etimedout|eai_again|socket hang up`)

// transientServerRe matches a bare server status without a named
// network cause. A model error carrying one of these codes parks: the
// model check runs first.
var transientServerRe = regexp.MustCompile(`(?i)\b50[234]\b|bad gateway|service unavailable`)

// BuiltinCredentialUnverified matches the engine's own wording for an
// agent session whose credential check failed, in its raw form and in
// the sentence form of the run history. The cause that follows is
// provider specific (a missing virtual key, a refused key), so the
// wording alone marks the failure as an authentication problem.
// It is shared with IsUnusable so the two checks cannot drift apart.
var BuiltinCredentialUnverified = regexp.MustCompile(`(?i)credential_unverified|could not confirm its credential|credential (?:was )?refused or could not be confirmed`)

// Classify names why one attempt failed from its stored error text.
// Precedence is fixed: usage limit first (as in IsUnusable), then
// crash or a named network cause (as in IsUnusable, so a crash or
// network cause named alongside a parking wording still retries),
// then missing model, then a bare server status without a network
// cause, then CLI or version, authentication, and last the engine's
// credential-unverified wording. Anything matching nothing is unknown
// and keeps today's retry behaviour without ever parking silently.
func Classify(text string) FailureClass {
	switch {
	case BuiltinLimit.MatchString(text):
		return FailureLimit
	case BuiltinCrash.MatchString(text):
		return FailureCrash
	case transientNetworkRe.MatchString(text):
		return FailureTransient
	case BuiltinModelError.MatchString(text) || missingModelRe.MatchString(text):
		return FailureModel
	case transientServerRe.MatchString(text):
		return FailureTransient
	case BuiltinCLIVersion.MatchString(text):
		return FailureCLIVersion
	case BuiltinUnusable.MatchString(text):
		return FailureAuth
	case BuiltinCredentialUnverified.MatchString(text):
		return FailureAuth
	}
	return FailureUnknown
}
