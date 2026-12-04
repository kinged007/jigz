// Package config resolves the loop's runtime settings from .jigz/config.yaml
// with environment overrides, and derives the repo identity from git.
package config

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"gopkg.in/yaml.v3"

	fleetconfig "github.com/kinged007/jigz/internal/fleetconfig"
	"github.com/kinged007/jigz/internal/machine"
)

// Config holds the resolved runtime settings for one loop run.
type Config struct {
	Repo  string `yaml:"repo"`
	Token string `yaml:"token"`

	Dir       string // repo root (sortie dir is Dir/.jigz)
	SortieBin string // resolved sortie binary path
	EnvFile   string // path to generated env file passed via --env-file
	Tracker   string // tracker project, always == Repo
	// Filters are the per-loop query filters by work slug, used when the
	// work entry has no query_filter of its own.
	Filters map[string]string `yaml:"filters"`
	// Assignees is the global assignee scope: the GitHub users whose
	// assigned items the loops watch. Empty means @me, today's
	// behavior. A work entry's assignees replaces this for that
	// entry's loops only.
	Assignees []string
	// Labels are the GitHub labels setup ensures exist (create-or-edit;
	// labels absent here are left alone). No labels: key = none.
	Labels     []Label `yaml:"labels"`
	Workspaces string  // .jigz/workspaces under Dir
	Cleanup    Cleanup
	Sleep      Sleep
	// GitHub is the dashboard's GitHub enrichment and question scanning.
	GitHub fleetconfig.GitHub

	// Engine is the engine: section. Empty fields mean the engine
	// defaults (kinged007/sortie v1.31.0-pi.github-pr.1).
	Engine machine.Engine
	// OperatingHours gates every loop. No windows means 24/7.
	OperatingHours machine.Hours
	// TrackerDefaults and Hooks are the defaults every work entry may
	// override with its tracker: and hooks: blocks.
	TrackerDefaults Tracker
	Hooks           Hooks
	// Agents and Pools are the fleet; both share one name space. Work is
	// the work: section keyed by slug.
	Agents map[string]Agent
	Pools  map[string][]string
	Work   map[string]Work
}

// Budget caps the tokens one workflow may use per period.
type Budget struct {
	Period       string
	Location     *time.Location
	MaxTokens    int64
	WarnPercent  int
	PollInterval time.Duration
	MaxUSD       float64
	End          string
}

type budgetFile struct {
	Period       string  `yaml:"period"`
	Timezone     string  `yaml:"timezone"`
	MaxTokens    int64   `yaml:"max_tokens"`
	WarnPercent  int     `yaml:"warn_percent"`
	OnExceed     string  `yaml:"on_exceed"`
	PollInterval string  `yaml:"poll_interval"`
	MaxUSD       float64 `yaml:"max_usd"`
	End          string  `yaml:"end"`
}

const (
	defaultWarnPercent  = 80
	defaultBudgetPoll   = time.Minute
	defaultBudgetTZName = "UTC"
)

func (f budgetFile) resolve(key string) (Budget, error) {
	b := Budget{
		Period: f.Period, MaxTokens: f.MaxTokens, WarnPercent: f.WarnPercent,
		PollInterval: defaultBudgetPoll, MaxUSD: f.MaxUSD, End: f.End,
	}
	if b.End == "" {
		b.End = machine.EndStop
	}
	if b.WarnPercent == 0 {
		b.WarnPercent = defaultWarnPercent
	}
	if f.MaxTokens < 0 {
		return b, fmt.Errorf("%smax_tokens must not be negative", key)
	}
	if f.MaxUSD < 0 {
		return b, fmt.Errorf("%smax_usd must not be negative", key)
	}
	if b.WarnPercent < 1 || b.WarnPercent > 100 {
		return b, fmt.Errorf("%swarn_percent must be between 1 and 100", key)
	}
	if f.OnExceed != "" && f.OnExceed != "pause" {
		return b, fmt.Errorf("%son_exceed: %q is not supported (only pause)", key, f.OnExceed)
	}
	if err := validateEnd(f.End, strings.TrimSuffix(key, ".")); err != nil {
		return b, err
	}
	switch f.Period {
	case "5h", "weekly", "monthly":
	case "":
		if f.MaxTokens > 0 {
			return b, fmt.Errorf("%speriod is required when max_tokens is set (5h, weekly or monthly)", key)
		}
	default:
		return b, fmt.Errorf("%speriod: %q is not 5h, weekly or monthly", key, f.Period)
	}
	tz := f.Timezone
	if tz == "" {
		tz = defaultBudgetTZName
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return b, fmt.Errorf("%stimezone: %q is not an IANA time zone", key, tz)
	}
	b.Location = loc
	if f.PollInterval != "" {
		v, err := time.ParseDuration(f.PollInterval)
		if err != nil || v <= 0 {
			return b, fmt.Errorf("%spoll_interval: %q is not a positive duration (for example 1m)", key, f.PollInterval)
		}
		b.PollInterval = v
	}
	return b, nil
}

// Budgets returns the resolved budget of every work entry that has one,
// keyed by work slug. An entry with MaxTokens 0 is disabled.
func (c *Config) Budgets() map[string]Budget {
	out := map[string]Budget{}
	for slug, w := range c.Work {
		if w.Budget != nil {
			out[slug] = *w.Budget
		}
	}
	return out
}

// CheckBudgets fails when a work entry with a budget has no workflow
// document: either WORKFLOW.<slug>.md or, for a split entry, one of its
// WORKFLOW.<slug>-*.md loops.
func (c *Config) CheckBudgets() error {
	names := make([]string, 0, len(c.Work))
	for n := range c.Work {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if c.Work[n].Budget == nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(c.Dir, ".jigz", "workflows", "WORKFLOW."+n+".md")); err == nil {
			continue
		}
		if matches, _ := filepath.Glob(filepath.Join(c.Dir, ".jigz", "workflows", "WORKFLOW."+n+"-*.md")); len(matches) > 0 {
			continue
		}
		return fmt.Errorf("work.%s: no WORKFLOW.%s.md in .jigz/workflows", n, n)
	}
	return nil
}

// Cleanup configures the workspace cleanup command.
type Cleanup struct {
	Enabled    bool
	Interval   time.Duration
	Command    string
	MaxAgeDays int
	DryRun     bool
	Timeout    time.Duration
}

type cleanupFile struct {
	Enabled    bool   `yaml:"enabled"`
	Interval   string `yaml:"interval"`
	Command    string `yaml:"command"`
	MaxAgeDays int    `yaml:"max_age_days"`
	DryRun     bool   `yaml:"dry_run"`
	Timeout    string `yaml:"timeout"`
}

// Sleep configures idle sleep: the supervisor stops the engine children
// after IdleTimeout without work and starts them again after WakeInterval.
type Sleep struct {
	Enabled      bool
	IdleTimeout  time.Duration
	WakeInterval time.Duration
}

type sleepFile struct {
	Enabled      bool   `yaml:"enabled"`
	IdleTimeout  string `yaml:"idle_timeout"`
	WakeInterval string `yaml:"wake_interval"`
}

func (f sleepFile) resolve() (Sleep, error) {
	s := Sleep{Enabled: f.Enabled}
	for _, d := range []struct {
		key, val string
		dst      *time.Duration
	}{{"idle_timeout", f.IdleTimeout, &s.IdleTimeout}, {"wake_interval", f.WakeInterval, &s.WakeInterval}} {
		if d.val == "" {
			if s.Enabled {
				return s, fmt.Errorf("sleep.%s is required when sleep.enabled is true", d.key)
			}
			continue
		}
		v, err := time.ParseDuration(d.val)
		if err != nil || v <= 0 {
			return s, fmt.Errorf("sleep.%s: %q is not a positive duration (for example 15m)", d.key, d.val)
		}
		*d.dst = v
	}
	return s, nil
}

const defaultCleanupTimeout = 10 * time.Minute

func (f cleanupFile) resolve() (Cleanup, error) {
	c := Cleanup{
		Enabled: f.Enabled, Command: strings.TrimSpace(f.Command),
		MaxAgeDays: f.MaxAgeDays, DryRun: f.DryRun, Timeout: defaultCleanupTimeout,
	}
	for _, d := range []struct {
		key, val string
		dst      *time.Duration
	}{{"interval", f.Interval, &c.Interval}, {"timeout", f.Timeout, &c.Timeout}} {
		if d.val == "" {
			continue
		}
		v, err := time.ParseDuration(d.val)
		if err != nil || v <= 0 {
			return c, fmt.Errorf("cleanup.%s: %q is not a positive duration (for example 6h)", d.key, d.val)
		}
		*d.dst = v
	}
	if !c.Enabled {
		return c, nil
	}
	if c.Command == "" {
		return c, errors.New("cleanup.command is required when cleanup.enabled is true")
	}
	if c.Interval == 0 {
		return c, errors.New("cleanup.interval is required when cleanup.enabled is true")
	}
	if c.MaxAgeDays <= 0 {
		return c, errors.New("cleanup.max_age_days must be a positive number of days when cleanup.enabled is true")
	}
	return c, nil
}

// CheckCleanup fails when cleanup is enabled and max_age_days is not
// less than workspace.retention_days in a workflow file. Files without
// retention_days are ignored.
func (c *Config) CheckCleanup() error {
	if !c.Cleanup.Enabled {
		return nil
	}
	files, err := filepath.Glob(filepath.Join(c.Dir, ".jigz", "workflows", "WORKFLOW.*.md"))
	if err != nil {
		return err
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		days, ok := retentionDays(raw)
		if ok && c.Cleanup.MaxAgeDays >= days {
			return fmt.Errorf("cleanup.max_age_days (%d) must be less than workspace.retention_days (%d) in %s",
				c.Cleanup.MaxAgeDays, days, filepath.Base(f))
		}
	}
	return nil
}

// retentionDays reads workspace.retention_days from a workflow's front
// matter, the block between the first two --- lines.
func retentionDays(workflow []byte) (int, bool) {
	lines := strings.Split(string(workflow), "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return 0, false
	}
	for _, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if line == "---" {
			break
		}
		if val, ok := strings.CutPrefix(line, "retention_days:"); ok {
			val, _, _ = strings.Cut(val, " #")
			n, err := strconv.Atoi(strings.TrimSpace(val))
			return n, err == nil
		}
	}
	return 0, false
}

// Label is one GitHub label managed by `jig setup`.
type Label struct {
	Name        string `yaml:"name"`
	Color       string `yaml:"color"`
	Description string `yaml:"description"`
}

// configFile is the document of .jigz/config.yaml.
type configFile struct {
	Repo      string             `yaml:"repo"`
	Token     string             `yaml:"token"`
	Filters   map[string]string  `yaml:"filters"`
	Assignees []string           `yaml:"assignees"`
	Labels    []Label            `yaml:"labels"`
	Cleanup   cleanupFile        `yaml:"cleanup"`
	Sleep     sleepFile          `yaml:"sleep"`
	GitHub    fleetconfig.GitHub `yaml:"github"`

	Engine         machine.Engine      `yaml:"engine"`
	OperatingHours machine.Hours       `yaml:"operating_hours"`
	Tracker        Tracker             `yaml:"tracker"`
	Hooks          Hooks               `yaml:"hooks"`
	Agents         map[string]Agent    `yaml:"agents"`
	Pools          map[string][]string `yaml:"pools"`
	Work           map[string]workFile `yaml:"work"`
}

// removedKeys are the keys the single-file model replaces. The error
// names the replacement where one exists.
var removedKeys = map[string]string{
	"milestone": "milestone is not configurable",
	"assignee":  "use assignees: (a list of GitHub usernames) instead",
	"workflows": "workflows.<name>.budget moves to work.<slug>.budget",
}

// parseFile decodes the config file and rejects unknown keys at every
// level, naming the field path of the key.
func parseFile(raw []byte) (configFile, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(raw, &root); err != nil {
		return configFile{}, fmt.Errorf("parse .jigz/config.yaml: %w", err)
	}
	if root.Kind != 0 && len(root.Content) > 0 {
		doc := root.Content[0]
		if doc.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(doc.Content); i += 2 {
				key := doc.Content[i].Value
				if repl, ok := removedKeys[key]; ok {
					return configFile{}, fmt.Errorf("parse .jigz/config.yaml: unknown key %q (%s)", key, repl)
				}
			}
		}
		if err := checkKeys(doc, reflect.TypeOf(configFile{}), ""); err != nil {
			return configFile{}, fmt.Errorf("parse .jigz/config.yaml: %w", err)
		}
		if err := checkTimingInts(doc); err != nil {
			return configFile{}, err
		}
	}
	var file configFile
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return configFile{}, fmt.Errorf("parse .jigz/config.yaml: %w", err)
	}
	return file, nil
}

// Load reads .jigz/config.yaml under dir (repo root), applies environment
// overrides, and derives git-based defaults. The config file must exist:
// a fresh checkout needs `jig setup` first, and running without
// it would silently fall back to defaults (wrong labels, no query
// scope) and dispatch on items the operator never scoped.
func Load(dir string) (*Config, error) {
	c := &Config{Dir: dir, Filters: map[string]string{}, Cleanup: Cleanup{Timeout: defaultCleanupTimeout}}
	if dir == "" {
		return nil, errors.New("config dir must not be empty")
	}
	MigrateRepoDir(dir)
	raw, err := os.ReadFile(filepath.Join(dir, ".jigz", "config.yaml"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no .jigz/config.yaml in %s (run `jig setup` first)", dir)
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	if len(raw) > 0 {
		file, err := parseFile(raw)
		if err != nil {
			return nil, err
		}
		if err := file.GitHub.Validate(); err != nil {
			return nil, err
		}
		c.GitHub = file.GitHub
		c.Repo, c.Token = file.Repo, file.Token
		c.Filters = file.Filters
		if err := validateAssignees("assignees", file.Assignees); err != nil {
			return nil, err
		}
		c.Assignees = file.Assignees
		c.Labels = file.Labels
		cl, err := file.Cleanup.resolve()
		if err != nil {
			return nil, err
		}
		c.Cleanup = cl
		sl, err := file.Sleep.resolve()
		if err != nil {
			return nil, err
		}
		c.Sleep = sl
		c.Engine = file.Engine
		c.OperatingHours = file.OperatingHours
		c.TrackerDefaults = file.Tracker
		c.Hooks = file.Hooks
		c.Agents = file.Agents
		c.Pools = file.Pools
		c.Work = map[string]Work{}
		for slug, wf := range file.Work {
			w, err := wf.resolve(slug)
			if err != nil {
				return nil, err
			}
			c.Work[slug] = w
		}
		if err := c.validateModel(); err != nil {
			return nil, err
		}
	}
	if c.Filters == nil {
		c.Filters = map[string]string{}
	}
	if c.Agents == nil {
		c.Agents = map[string]Agent{}
	}
	if c.Pools == nil {
		c.Pools = map[string][]string{}
	}
	if c.Work == nil {
		c.Work = map[string]Work{}
	}
	if v := os.Getenv("JIG_REPO"); v != "" {
		c.Repo = v
	}
	if v := os.Getenv("JIG_TOKEN"); v != "" {
		c.Token = v
	}
	if c.Repo == "" {
		slug, err := detectRepo(dir)
		if err != nil {
			return nil, err
		}
		c.Repo = slug
	}
	c.Repo = NormalizeRepo(c.Repo)
	if c.Repo == "" || !strings.Contains(c.Repo, "/") {
		return nil, fmt.Errorf("expected owner/name, got %q (set repo: in .jigz/config.yaml or JIG_REPO)", c.Repo)
	}
	if c.Token == "" {
		if v := os.Getenv("GITHUB_TOKEN"); v != "" {
			c.Token = v
		} else if v := os.Getenv("GH_TOKEN"); v != "" {
			c.Token = v
		}
	}
	c.Tracker = c.Repo
	c.Workspaces = filepath.Join(dir, ".jigz", "workspaces")
	return c, nil
}

// LoadToken returns the token Load would take from JIG_TOKEN or the token:
// key of dir's .jigz/config.yaml, "" when neither is set. Unlike Load it
// does not migrate directories or run git, so the dashboard can call it on
// every pass.
func LoadToken(dir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, ".jigz", "config.yaml"))
	if err != nil {
		return "", fmt.Errorf("read config: %w", err)
	}
	file, err := parseFile(raw)
	if err != nil {
		return "", err
	}
	if v := os.Getenv("JIG_TOKEN"); v != "" {
		return v, nil
	}
	return file.Token, nil
}

// LoadGitHub reads only the github block of dir's .jigz/config.yaml. It is
// the cheap read the dashboard repeats so a config edit applies without a
// restart.
func LoadGitHub(dir string) (fleetconfig.GitHub, error) {
	raw, err := os.ReadFile(filepath.Join(dir, ".jigz", "config.yaml"))
	if err != nil {
		return fleetconfig.GitHub{}, fmt.Errorf("read config: %w", err)
	}
	file, err := parseFile(raw)
	if err != nil {
		return fleetconfig.GitHub{}, err
	}
	if err := file.GitHub.Validate(); err != nil {
		return fleetconfig.GitHub{}, err
	}
	return file.GitHub, nil
}

// MigrateRepoDir moves a repo-local `.sortie/` directory to `.jigz/`
// so an install made before the rename keeps its config, workflows,
// logs, workspaces and generated env. Idempotent: when `.jigz` already
// exists, a leftover `.sortie` is left alone. Fails are silent here;
// callers that need the config surface the missing file themselves.
// ponytail: rename is enough for now, merge when both hold files.
func MigrateRepoDir(dir string) {
	old := filepath.Join(dir, ".sortie")
	cur := filepath.Join(dir, ".jigz")
	if _, err := os.Stat(cur); err == nil {
		return
	}
	_ = os.Rename(old, cur)
}

// AssigneeScope renders the tracker query fragment scoping a loop to
// items assigned to any one of names: one assignee: term, with several
// users comma-joined. One term is an OR; separate terms are an AND,
// both in the engine's harness (internal/fakegithub) and on GitHub, so
// the multi-user form stays a single term. Empty means @me, today's
// behavior.
func AssigneeScope(names []string) string {
	if len(names) == 0 {
		return "assignee:@me"
	}
	return "assignee:" + strings.Join(names, ",")
}

// assigneeValue is the JIG_ASSIGNEE form of the scope: @me when unset,
// else the comma-joined users.
func assigneeValue(names []string) string {
	if len(names) == 0 {
		return "@me"
	}
	return strings.Join(names, ",")
}

// AssigneesForLoop resolves the assignee scope of a loop: the work
// entry's override when the loop belongs to an entry that sets one,
// else the global scope. name is a work slug or a split loop name
// (<slug>-<group>); the longest matching slug wins.
func (c *Config) AssigneesForLoop(name string) []string {
	best := ""
	for slug := range c.Work {
		if name != slug && !strings.HasPrefix(name, slug+"-") {
			continue
		}
		if len(slug) > len(best) {
			best = slug
		}
	}
	if best != "" {
		if a := c.Work[best].Assignees; len(a) > 0 {
			return a
		}
	}
	return c.Assignees
}

// FilterFor returns the query filter for a loop: the work entry's
// query_filter (the complete tracker query) when set, else the filters:
// entry of the slug, else "". Jigz appends the assignee scope at launch,
// so a filter carries an assignee: term (@me by default).
func (c *Config) FilterFor(name string) string {
	base := c.Work[name].QueryFilter
	if base == "" {
		base = c.Filters[name]
	}
	if base == "" {
		return ""
	}
	return base + " " + AssigneeScope(c.AssigneesForLoop(name))
}

// Env returns the environment for one engine subprocess. token is the
// loop's tracker credential from TrackerToken; it travels as
// SORTIE_TRACKER_API_KEY. JIG_ASSIGNEE carries the global assignee
// scope (@me when unset) for prompt files; a loop-level override
// changes only that loop's tracker filter.
func (c *Config) Env(token string) []string {
	return []string{
		"SORTIE_TRACKER_PROJECT=" + c.Tracker,
		"JIG_TRACKER_PROJECT=" + c.Tracker,
		"SORTIE_TRACKER_API_KEY=" + token,
		"JIG_WORKSPACES=" + c.Workspaces,
		"JIG_ASSIGNEE=" + assigneeValue(c.Assignees),
	}
}

// TrackerToken returns the credential of a loop whose tracker settings
// are t: the value of t.ApiKey when it is set, else the token chain
// (JIG_TOKEN, token:, GITHUB_TOKEN, GH_TOKEN). A set api_key whose
// variable is empty is an error; the chain is not a fallback.
func (c *Config) TrackerToken(t Tracker) (string, error) {
	if !t.ApiKey.set() {
		return c.Token, nil
	}
	tok, ok := t.ApiKey.resolve()
	if !ok {
		return "", unsetKeyError("tracker.api_key", t.ApiKey.FromEnv)
	}
	return tok, nil
}

func unsetKeyError(key, name string) error {
	return fmt.Errorf("%s refers to the environment variable %s, which is not set. Export %s or remove the api_key line to use JIG_TOKEN, token:, GITHUB_TOKEN or GH_TOKEN", key, name, name)
}

// CheckTrackerKeys reports a tracker.api_key, in the defaults or in a
// work entry, whose environment variable is not set.
func (c *Config) CheckTrackerKeys() error {
	if name := c.TrackerDefaults.ApiKey.Unresolved(); name != "" {
		return unsetKeyError("tracker.api_key", name)
	}
	for _, slug := range sortedNames(c.Work) {
		if t := c.Work[slug].Tracker; t != nil {
			if name := t.ApiKey.Unresolved(); name != "" {
				return unsetKeyError("work."+slug+".tracker.api_key", name)
			}
		}
	}
	return nil
}

// CheckToken reports an error when no credential resolved: an unset
// tracker.api_key variable, or, without tracker.api_key, an empty token
// chain. An empty token reaches the engine as SORTIE_TRACKER_API_KEY= and
// surfaces there as an authentication failure partway into a run, with
// the loop already claimed and the agent mid-work. Failing here names
// the cause instead.
func (c *Config) CheckToken() error {
	if err := c.CheckTrackerKeys(); err != nil {
		return err
	}
	if c.Token != "" || c.TrackerDefaults.ApiKey.set() {
		return nil
	}
	return errors.New("no GitHub token found. Set one of JIG_TOKEN, token: in .jigz/config.yaml, GITHUB_TOKEN, or GH_TOKEN (see the GitHub token section of the README)")
}

// detectRepo derives owner/name from the git remote in dir.
func detectRepo(dir string) (string, error) {
	out, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", errors.New("cannot detect repo from git remote (not a git checkout or no origin remote? set repo: in .jigz/config.yaml or JIG_REPO)")
	}
	return NormalizeRepo(strings.TrimSpace(string(out))), nil
}

// NormalizeRepo reduces a git remote URL to its owner/name slug, so the
// same parser serves config, setup, and the display name.
func NormalizeRepo(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "/")
	s = strings.TrimSuffix(s, ".git")
	if i := strings.Index(s, "github.com"); i >= 0 {
		s = s[i+len("github.com"):]
	}
	s = strings.Trim(s, "/:")
	if strings.HasPrefix(s, "git@") {
		s = strings.TrimPrefix(s, "git@")
	}
	if strings.Count(s, "/") > 1 {
		parts := strings.Split(s, "/")
		s = strings.Join(parts[len(parts)-2:], "/")
	}
	return s
}
