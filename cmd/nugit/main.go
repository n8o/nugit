// Command nugit is the thin-keystone CLI from the re-shaped plan: it renders the
// unified PR view from a repo's own committed artifacts. No index, no
// content-addressing, no embeddings, no merge driver — those are deferred until
// the keystone proves pull (see PLAN.md).
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"github.com/n8o/nugit/internal/adopt"
	"github.com/n8o/nugit/internal/agentcfg"
	"github.com/n8o/nugit/internal/beads"
	"github.com/n8o/nugit/internal/c4"
	"github.com/n8o/nugit/internal/claim"
	"github.com/n8o/nugit/internal/config"
	"github.com/n8o/nugit/internal/consistency"
	"github.com/n8o/nugit/internal/deploy"
	"github.com/n8o/nugit/internal/distill"
	"github.com/n8o/nugit/internal/doctor"
	"github.com/n8o/nugit/internal/editgate"
	"github.com/n8o/nugit/internal/engine"
	"github.com/n8o/nugit/internal/gitutil"
	"github.com/n8o/nugit/internal/hygiene"
	"github.com/n8o/nugit/internal/icepanel"
	"github.com/n8o/nugit/internal/knowledge"
	"github.com/n8o/nugit/internal/localmem"
	"github.com/n8o/nugit/internal/mcp"
	"github.com/n8o/nugit/internal/model"
	"github.com/n8o/nugit/internal/modelfacts"
	"github.com/n8o/nugit/internal/notion"
	"github.com/n8o/nugit/internal/nudge"
	"github.com/n8o/nugit/internal/obsidian"
	"github.com/n8o/nugit/internal/orphans"
	"github.com/n8o/nugit/internal/overlap"
	"github.com/n8o/nugit/internal/promote"
	"github.com/n8o/nugit/internal/ratify"
	"github.com/n8o/nugit/internal/reinforce"
	"github.com/n8o/nugit/internal/render"
	"github.com/n8o/nugit/internal/replay"
	"github.com/n8o/nugit/internal/retrieval"
	"github.com/n8o/nugit/internal/reverts"
	"github.com/n8o/nugit/internal/review"
	"github.com/n8o/nugit/internal/scaffold"
	"github.com/n8o/nugit/internal/skillopt"
	"github.com/n8o/nugit/internal/skills"
	"github.com/n8o/nugit/internal/trailers"
	usagelog "github.com/n8o/nugit/internal/usage"
	"github.com/n8o/nugit/internal/verify"
)

const usage = `nugit — git-native PR view (thin keystone)

usage:
  nugit adopt [flags]         read-only brownfield report: what the repo's prose claims vs what is there
  nugit init [flags]          scaffold .nugit/ and bootstrap a C4 model
  nugit agent [flags]         print/install the MCP wiring config for a coding agent
  nugit skill [flags]         print/install the agent skill files that teach an agent to use nugit
  nugit context [flags]       scoped, typed knowledge bundle for a path (for agents)
  nugit mcp [flags]           run the MCP stdio server (exposes context() to agents)
  nugit stats [flags]         aggregate the local context() usage log (+ edit coverage, per session);
                              -rules [-days 90]: rule hygiene — unused, dead-path, never-fired rules (ADR-0058);
                              -reviewers [-months 6] [-ref R]: merged changes, reverts and a size-matched
                              clean set per month, from first-parent history (ADR-0059)
  nugit remember [flags]      jot ephemeral working memory (.nugit-local/, gitignored)
  nugit objective [claim <id>] show, or claim, the objective this branch's session works toward (ADR-0048)
  nugit orphans [flags]       report work started toward an objective and then left (ADR-0048, read-only)
  nugit overlap [flags]       open PRs and pushed branches that change this branch's files, components
                              or store keys, and which would conflict (ADR-0065, read-only)
  nugit distill [flags]       promote commit-trailer decisions/lessons to durable knowledge (as proposed)
  nugit ratify [flags] <id>…  promote proposed knowledge objects to the ratified corpus (ADR-0016)
  nugit reinforce [flags] <id> append-only reinforcement of a recurring lesson/decision (ADR-0019)
  nugit promote [flags] <id>  copy a ratified local record into the org hub's checkout (ADR-0035)
  nugit hook commit-msg <f>   git hook entrypoint: validate the commit-trailer block
                              (capture.commit_msg: nudge also prompts on significant commits)
  nugit hook pre-edit         Claude Code PreToolUse entrypoint (hook JSON on stdin): record
                              whether context() preceded the edit; context_gate: warn|block|off
  nugit hook session-start    Claude Code SessionStart entrypoint: tell the session its objective,
                              or how to claim one (ADR-0048)
  nugit hook evidence         Claude Code PostToolUse/UserPromptSubmit entrypoint: record that the
                              verify skill, a review or the tests ran; the commit-msg hook stamps
                              "verified:" from it (verify.gate: off|observe|enforce, ADR-0056)
  nugit c4 render [flags]      render the C4 model as Mermaid
  nugit c4 gen-rules [flags]   generate go-arch-lint YAML from the C4 model
  nugit c4 export [flags]      export the C4 model (-format icepanel) as an import payload
  nugit c4 preview [flags]     live C4 diagrams via local Structurizr renderer (Docker)
  nugit landscape render [flags] render the ORG landscape (shared systems + owners) as Mermaid
  nugit deploy [flags]        deterministic deployable-container inventory (Dockerfiles + CMake)
  nugit model facts [flags]   deterministic grounding bundle for the bootstrap agent
  nugit doctor [flags]        setup pre-flight health checks
  nugit review [flags]        browser queue for the candidate lane (local server)
  nugit plan check [flags]    lint the Beads plan store the way pr-render reads it
  nugit plan normalize [flags] canonicalize the store so concurrent agents stop conflicting
  nugit obsidian [flags]      (re)generate .nugit/INDEX.md for the Obsidian vault
  nugit notion publish [flags] publish the knowledge corpus to a Notion database
  nugit export [flags]        export the knowledge store as eval cases (skillopt JSONL | replay tasks)
  nugit explain [check]       rationale + remediation for a consistency check
  nugit pr-render [flags]      compute & render the unified PR view
  nugit version

agent flags:
  -C dir         repo directory (default ".")
  -client c      claude-code (default) | cursor | codex | opencode | generic
  -install       write the config file (claude-code only; others print the snippet)
  -force         with -install: overwrite an existing .mcp.json
  -hook          with -install: also merge the pre-edit PreToolUse hook (ADR-0042),
                 the SessionStart objective digest (ADR-0048) and the verify-evidence
                 PostToolUse/UserPromptSubmit hook (ADR-0056) into
                 .claude/settings.json (existing settings are kept)
  -bin path      nugit binary to embed (default "nugit", resolved from PATH)

skill flags:
  -C dir         repo directory (default ".")
  -install       write .claude/skills/**/SKILL.md (default: print them)
  -force         with -install: overwrite an existing, differing SKILL.md
  -name n        install/print only this skill (default: all)

context flags:
  -C dir         repo directory (default ".")
  -path p        file or dir the agent is operating on (required)
  -task t        task description for keyword matching
  -budget n      token budget (default 4000)
  -format f      markdown (default) | json

adopt flags:
  -C dir              repo directory (default ".")
  -format f           markdown (default: the adoption pitch) | json
  -peer name=path     a sibling checkout to attribute cited paths to, repeatable.
                      Defaults to peers: in .nugit/config.yml when there is one;
                      this flag is how a repo that has not adopted nugit yet
                      names its siblings (ADR-0032, ADR-0038).
  -write-candidates   ALSO write the runbook candidates into .nugit/lessons/ as
                      status: proposed (the candidate lane, ADR-0016). Nothing
                      else is ever written — the model and config are init's job.

init flags:
  -C dir            repo directory (default ".")
  -mode m           c4 enforcement written to config: warn (default) | enforce
  -layout l         model layout: cmake|python|ts (language edges) | container|toplevel|flat
                    (default: auto — Go import graph, else CMake, else structural)
  -component-dirs d comma-separated container dirs for structural layout
  -no-model         scaffold only; write a template workspace.dsl
  -force            overwrite existing .nugit files

export flags:
  -C dir         repo directory (default ".")
  -format f      skillopt (default) — JSONL eval cases for a skill optimizer (ADR-0027)
                 tasks — replay benchmark tasks mined from closed beads + their commits (ADR-0044)
  -o path        write the output here instead of stdout
  -min-tier t    high-2 (default: emit thin triggers too) | high-3 (rich triggers only)
  -peers         span the corpus across peer/hub lessons too (ADR-0035; off = byte-identical to before)
  -report path   write the full JSON report here (a summary always goes to stderr)
  -branch ref    tasks: target branch to mine (default: origin/HEAD, origin/main, origin/master, main, master)
  -require-tests tasks: only tasks whose solution added/modified tests
  -allow-multi   tasks: keep multi-bead / tests-unrelated tasks, tagged, instead of skipping (ADR-0045)
  -since date    tasks: only solutions landed on/after date (YYYY-MM-DD or RFC3339)
  -limit n       tasks: keep the n newest tasks (0 = all)

promote flags:
  -C dir         repo directory (default ".")
  -to peer       destination peer name (default: the configured org.hub)
  -force         overwrite an occupied path / override the near-duplicate refusal
  -dry-run       print what would be written, and where, without writing it

review flags:
  -C dir         repo directory (default ".")
  -port n        loopback port (default 0 — pick a free one)
  -no-open       print the URL instead of opening a browser

plan flags:
  check      -C dir  -ref r    lint the store at a ref ("" reads the working tree)
             -fail-on f        exit non-zero on: fail (default) | warn | none
  normalize  -C dir  -write    canonicalize the store (default: report what would change)
             -split            shard into .beads/plans/<plan>.jsonl, one file per plan
             -per-bead         with -split: one file per bead, .beads/plans/<plan>/<bead>.jsonl,
                               so PRs changing different beads never conflict (kept once used)
             -merge ref        with -split: keep what ref's store has that a stale database would revert
             -merge-base f     with -merge: the merge base, for an exact three-way merge; -write
                               replaces it with the next one (keep the file, never save bd's export over it)
             -plans p,…        with -merge: export these plans too (default: only the branch
                               objective's plan; "all" exports every plan)

overlap flags:
  -C dir         repo directory (default ".")
  -base ref      target branch (default: origin's HEAD, e.g. origin/main)
  -head ref      the change to compare (default "HEAD"; on the target itself, only -pairs runs)
  -recent n      count a pushed branch with no open PR when pushed within n days (default 14; 0: PRs only)
  -remote name   the remote whose fetched branches are read (default "origin")
  -no-github     do not ask gh for open pull requests (branches only)
  -pairs         also compare every two pieces of open work with each other
  -format f      markdown (default) | json

pr-render flags:
  -C dir         repo directory (default ".")
  -base ref      base ref / target branch (default "HEAD~1")
  -head ref      head ref (default "HEAD")
  -format f      one of: markdown (default), check-run, json
  -overlap       add the open work that overlaps this PR (as nugit overlap reads it; never a finding)
  -fail-on sev   exit non-zero when findings reach this severity: fail|warn|none (default "fail")
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "adopt":
		os.Exit(cmdAdopt(os.Args[2:]))
	case "init":
		os.Exit(cmdInit(os.Args[2:]))
	case "agent":
		os.Exit(cmdAgent(os.Args[2:]))
	case "skill":
		os.Exit(cmdSkill(os.Args[2:]))
	case "context":
		os.Exit(cmdContext(os.Args[2:]))
	case "mcp":
		os.Exit(cmdMCP(os.Args[2:]))
	case "stats":
		os.Exit(cmdStats(os.Args[2:]))
	case "notion":
		os.Exit(cmdNotion(os.Args[2:]))
	case "remember":
		os.Exit(cmdRemember(os.Args[2:]))
	case "objective":
		os.Exit(cmdObjective(os.Args[2:]))
	case "orphans":
		os.Exit(cmdOrphans(os.Args[2:]))
	case "overlap":
		os.Exit(cmdOverlap(os.Args[2:]))
	case "hook":
		os.Exit(cmdHook(os.Args[2:]))
	case "distill":
		os.Exit(cmdDistill(os.Args[2:]))
	case "ratify":
		os.Exit(cmdRatify(os.Args[2:]))
	case "reinforce":
		os.Exit(cmdReinforce(os.Args[2:]))
	case "promote":
		os.Exit(cmdPromote(os.Args[2:]))
	case "landscape":
		os.Exit(cmdLandscape(os.Args[2:]))
	case "c4":
		os.Exit(cmdC4(os.Args[2:]))
	case "export":
		os.Exit(cmdExport(os.Args[2:]))
	case "explain":
		os.Exit(cmdExplain(os.Args[2:]))
	case "review":
		os.Exit(cmdReview(os.Args[2:]))
	case "plan":
		os.Exit(cmdPlan(os.Args[2:]))
	case "doctor":
		os.Exit(cmdDoctor(os.Args[2:]))
	case "deploy":
		os.Exit(cmdDeploy(os.Args[2:]))
	case "model":
		os.Exit(cmdModel(os.Args[2:]))
	case "obsidian":
		os.Exit(cmdObsidian(os.Args[2:]))
	case "pr-render":
		os.Exit(cmdPRRender(os.Args[2:]))
	case "version":
		fmt.Println(versionString())
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}

// versionString reports the real installed version with no ldflags: `go install
// …@v0.1.0` stamps Main.Version, and a local build stamps the VCS revision/dirty
// flag — so `nugit version` always reflects what you actually have.
func versionString() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "nugit (unknown)"
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return "nugit " + v
	}
	rev, dirty := "", ""
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
			if len(rev) > 12 {
				rev = rev[:12]
			}
		case "vcs.modified":
			if s.Value == "true" {
				dirty = "-dirty"
			}
		}
	}
	if rev != "" {
		return "nugit (devel " + rev + dirty + ")"
	}
	return "nugit (devel)"
}

// cmdAdopt is the brownfield adoption path (ADR-0036): it runs BEFORE `nugit
// init`, in a repo with no `.nugit/` at all, and computes the argument for
// adopting — the diff between what the repo's prose claims and what the code
// detectors actually find, plus how far behind each document is.
//
// Read-only by default and ALWAYS exit 0: this is a report, never a gate.
func cmdAdopt(args []string) int {
	fs := flag.NewFlagSet("adopt", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	format := fs.String("format", "markdown", "output: markdown | json")
	write := fs.Bool("write-candidates", false, "also write runbook candidates into .nugit/lessons/ as status: proposed")
	var peerFlags stringList
	fs.Var(&peerFlags, "peer", "sibling checkout as name=path, repeatable (default: peers: from config.yml)")
	_ = fs.Parse(args)
	if *format != "markdown" && *format != "json" {
		fmt.Fprintf(os.Stderr, "nugit adopt: unknown format %q (want: markdown | json)\n", *format)
		return 2
	}
	rep, err := adopt.Run(adopt.Options{
		RepoDir: *dir, WriteCandidates: *write, Peers: adoptPeers(*dir, peerFlags),
	})
	if err != nil {
		// Even a hard failure stays out of gate territory: report it and stop,
		// but never invite a caller to wire this into CI as a check.
		fmt.Fprintf(os.Stderr, "nugit adopt: %v\n", err)
		return 1
	}
	if *format == "json" {
		out, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Println(string(out))
	} else {
		fmt.Print(rep.Markdown())
	}
	fmt.Fprint(os.Stderr, rep.SummaryLine())
	return 0
}

// stringList is a repeatable string flag.
type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

// adoptPeers resolves the sibling checkouts adopt may attribute a cited path to
// (ADR-0038). `-peer name=path` wins outright when given; otherwise the
// `peers:` block of .nugit/config.yml is used when there is one, which also
// carries `org.hub` (ADR-0035) since a hub IS a configured peer.
//
// This resolution lives in the CLI on purpose: `internal/adopt` reads no
// `.nugit/` at all (ADR-0036 clause 1) and its primary caller is a repo that
// has none. A config that cannot be read is simply no peers — adopt is a
// report and must never fail on one.
func adoptPeers(repoDir string, flags []string) []adopt.Peer {
	if len(flags) > 0 {
		var out []adopt.Peer
		for _, f := range flags {
			name, p, ok := strings.Cut(f, "=")
			name, p = strings.TrimSpace(name), strings.TrimSpace(p)
			if !ok || name == "" || p == "" {
				fmt.Fprintf(os.Stderr, "nugit adopt: ignoring -peer %q (want name=path)\n", f)
				continue
			}
			if !filepath.IsAbs(p) {
				p = filepath.Join(repoDir, p)
			}
			out = append(out, adopt.Peer{Name: name, Dir: p})
		}
		return out
	}
	cfg, err := config.Load(repoDir)
	if err != nil {
		return nil
	}
	var out []adopt.Peer
	for _, p := range cfg.Peers {
		out = append(out, adopt.Peer{Name: p.Name, Dir: p.Dir(repoDir)})
	}
	return out
}

func cmdInit(args []string) int {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	mode := fs.String("mode", "warn", "c4 enforcement mode: warn|enforce")
	noModel := fs.Bool("no-model", false, "scaffold only; don't bootstrap a model")
	force := fs.Bool("force", false, "overwrite existing .nugit files")
	layout := fs.String("layout", "", "model layout: cmake|python|ts (language edges) or container|toplevel|flat (structural; default: Go import graph, else CMake, else structural)")
	componentDirs := fs.String("component-dirs", "", "comma-separated container dirs for structural layout (default: apps,libs,services,...)")
	_ = fs.Parse(args)

	var cdirs []string
	if *componentDirs != "" {
		for _, c := range strings.Split(*componentDirs, ",") {
			if c = strings.TrimSpace(c); c != "" {
				cdirs = append(cdirs, c)
			}
		}
	}

	res, err := scaffold.Run(scaffold.Options{
		RepoDir: *dir, Force: *force, NoModel: *noModel, Mode: *mode,
		Layout: *layout, ComponentDirs: cdirs,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit init: %v\n", err)
		return 1
	}

	for _, f := range res.Created {
		fmt.Printf("  created  %s\n", f)
	}
	for _, f := range res.Skipped {
		fmt.Printf("  skipped  %s (exists; -force to overwrite)\n", f)
	}
	if res.ForeignHook != "" {
		fmt.Printf("\nLeft %s alone — nugit did not write that hook (a commit linter?), and nugit never overwrites a commit contract it does not own, not even with -force.\nTo get trailer validation as well, add this line to it:\n  nugit hook commit-msg \"$1\"\n", res.ForeignHook)
	}
	fmt.Println()
	switch {
	case *noModel && res.DSLCreated:
		fmt.Println("Scaffolded .nugit/ with a template workspace.dsl. Define your components + paths globs, then run `nugit pr-render`.")
	case *noModel:
		fmt.Println("Scaffolded .nugit/. A workspace.dsl already exists (left unchanged); use -force to replace it with a template.")
	case res.ModelEmpty:
		fmt.Println("No components found — wrote a template workspace.dsl. Define your components and paths globs by hand.")
	case res.WroteModel && res.Backend != "":
		fmt.Printf("Bootstrapped a C4 model from %s: %d component(s), %d dependency edge(s), in %s mode.\n",
			res.Backend, res.Components, res.Edges, res.Mode)
		fmt.Println("Next: review .nugit/architecture/workspace.dsl, then run `nugit pr-render`.")
		if res.Mode == "warn" {
			fmt.Println("When the model is ratified, set c4.mode to `enforce` in .nugit/config.yml.")
		}
	case res.WroteModel && res.Structural:
		fmt.Printf("Bootstrapped a STRUCTURAL model: %d component(s) from the directory layout, no relationships derived, in %s mode.\n",
			res.Components, res.Mode)
		fmt.Println("Review .nugit/architecture/workspace.dsl — declare relationships by hand, or add a per-language analyzer to enforce them. Then run `nugit pr-render`.")
	case res.WroteModel:
		fmt.Printf("Bootstrapped a C4 model: %d component(s), %d dependency edge(s), in %s mode.\n",
			res.Components, res.Edges, res.Mode)
		fmt.Println("Next: review .nugit/architecture/workspace.dsl, then run `nugit pr-render`.")
		if res.Mode == "warn" {
			fmt.Println("When the model is ratified, set c4.mode to `enforce` in .nugit/config.yml.")
		}
		if res.PolyglotHint {
			fmt.Println("Note: this repo has apps/libs subtrees the Go model doesn't cover — for a whole-repo (polyglot) model, run `nugit init -force -layout container`.")
		}
	case res.Structural && res.Components > 0:
		fmt.Printf("A workspace.dsl already exists (left unchanged); the layout has %d component(s). Use -force to regenerate.\n", res.Components)
	case res.Components > 0:
		fmt.Printf("A workspace.dsl already exists (left unchanged); discovered %d component(s), %d edge(s). Use -force to regenerate.\n",
			res.Components, res.Edges)
	}
	fmt.Println()
	fmt.Println("Wire your coding agent (exposes the context() MCP tool):")
	fmt.Println("  nugit agent -client claude-code -install     # writes .mcp.json in this repo")
	fmt.Println("  nugit agent -client cursor|codex|opencode    # prints the snippet + where it goes")
	return 0
}

// cmdAgent prints (or, for claude-code, installs) the MCP config that wires
// `nugit mcp` into a coding agent — the missing step between capture (which
// works out of the box) and retrieval (which stays dark until the client
// knows how to launch the server).
func cmdAgent(args []string) int {
	fs := flag.NewFlagSet("agent", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	client := fs.String("client", "claude-code", "coding agent: claude-code|cursor|codex|opencode|generic")
	install := fs.Bool("install", false, "write the config file (claude-code only)")
	force := fs.Bool("force", false, "with -install: overwrite an existing .mcp.json")
	hook := fs.Bool("hook", false, "with -install: also merge the pre-edit hook into .claude/settings.json")
	bin := fs.String("bin", "", "nugit binary to embed (default \"nugit\", resolved from PATH)")
	_ = fs.Parse(args)

	c := agentcfg.Client(*client)
	text, dest, err := agentcfg.Snippet(c, *dir, *bin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit agent: %v\n", err)
		return 2
	}
	if !*install {
		fmt.Print(text)
		fmt.Printf("\n→ put this in %s\n", dest)
		return 0
	}
	if c != agentcfg.ClaudeCode {
		fmt.Fprintf(os.Stderr, "nugit agent: -install only supports claude-code (its config is project-scoped); for %s, merge this snippet into %s yourself:\n\n%s", c, dest, text)
		return 2
	}
	created, path, err := agentcfg.InstallClaudeCode(*dir, *bin, *force)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit agent: %v\n", err)
		return 1
	}
	if !created {
		fmt.Printf("  skipped  %s (exists — never merged automatically; -force to overwrite)\n\n", path)
		fmt.Printf("Merge this snippet manually:\n\n%s", text)
	} else {
		fmt.Printf("  created  %s\n", path)
	}
	if *hook {
		added, hpath, err := agentcfg.InstallClaudeCodeHooks(*dir, *bin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit agent: %v\n", err)
			return 1
		}
		for _, ev := range added {
			switch ev {
			case "PreToolUse":
				fmt.Printf("  merged   %s (PreToolUse %s → nugit hook pre-edit)\n", hpath, agentcfg.PreEditMatcher)
			case "SessionStart":
				fmt.Printf("  merged   %s (SessionStart %s → nugit hook session-start)\n", hpath, agentcfg.SessionStartMatcher)
			case "PostToolUse":
				fmt.Printf("  merged   %s (PostToolUse %s → nugit hook evidence)\n", hpath, agentcfg.EvidenceMatcher)
			case "UserPromptSubmit":
				fmt.Printf("  merged   %s (UserPromptSubmit → nugit hook evidence)\n", hpath)
			}
		}
		if len(added) == 0 {
			fmt.Printf("  ok       %s (nugit hooks already installed)\n", hpath)
		}
	}
	if created || *hook {
		fmt.Println("Restart Claude Code in this repo to pick up the change.")
	}
	return 0
}

// cmdSkill prints (or installs) the agent skill files that teach an agent to
// USE nugit — the half of adoption `nugit agent` does not cover. agent wires the
// MCP server so the `context` tool EXISTS; the skills are what tell an agent
// when to call it, what a trailer block is for, and that a declared architecture
// edge is not a suggestion. They ship in the binary (ADR-0035 point 4), so an
// adopting repo stops hand-copying them out of nugit's own checkout.
func cmdSkill(args []string) int {
	fs := flag.NewFlagSet("skill", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	install := fs.Bool("install", false, "write the skill files into .claude/skills/")
	force := fs.Bool("force", false, "with -install: overwrite an existing, differing SKILL.md")
	name := fs.String("name", "", "install/print only this skill (default: all)")
	_ = fs.Parse(args)

	if !*install {
		list := skills.All()
		if *name != "" {
			s, ok := skills.Get(*name)
			if !ok {
				fmt.Fprintf(os.Stderr, "nugit skill: unknown skill %q (have: %s)\n", *name, strings.Join(skills.Names(), ", "))
				return 2
			}
			list = []skills.Skill{s}
		}
		for i, s := range list {
			if i > 0 {
				fmt.Println()
			}
			fmt.Printf("----- %s -----\n", s.Path)
			fmt.Print(s.Content)
		}
		fmt.Fprintf(os.Stderr, "\n→ write these with `nugit skill -install` (they live in the repo, under .claude/skills/)\n")
		return 0
	}

	res, err := skills.Install(*dir, *force, *name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit skill: %v\n", err)
		return 1
	}
	skipped := 0
	for _, o := range res {
		switch {
		case o.Created:
			fmt.Printf("  created  %s\n", o.Path)
		case o.Unchanged:
			fmt.Printf("  current  %s (identical)\n", o.Path)
		default:
			skipped++
			fmt.Printf("  skipped  %s (exists and differs; -force to overwrite)\n", o.Path)
		}
	}
	if skipped > 0 {
		fmt.Println("\nSkipped files were left untouched — a SKILL.md may carry local edits, and nugit never merges prose it did not author.")
	}
	fmt.Println("\nCommit them with your next PR. Wire the MCP server too, if you have not: `nugit agent -client claude-code -install`.")
	return 0
}

// cmdHook implements git hook entrypoints. `nugit hook commit-msg <file>`
// validates the trailer block per config capture.commit_msg
// (warn|nudge|block|off). In nudge mode it additionally prompts with a
// trailer stub when a significant staged change carries no capture (ADR-0023);
// the nudge is advisory only and never blocks.
// cmdDistill promotes commit-trailer decisions/lessons into durable .nugit/ objects.
// cmdC4 renders the C4 model. `nugit c4 render -format mermaid`.
func cmdC4(args []string) int {
	if len(args) < 1 || (args[0] != "render" && args[0] != "gen-rules" && args[0] != "export" && args[0] != "preview") {
		fmt.Fprintln(os.Stderr, "nugit c4: usage: nugit c4 (render|gen-rules|export|preview) [-C dir] [flags]")
		return 2
	}
	sub := args[0]
	fs := flag.NewFlagSet("c4 "+sub, flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	format := fs.String("format", "mermaid", "render: mermaid | export: icepanel")
	out := fs.String("o", "", "write to this file instead of stdout (gen-rules/export)")
	port := fs.String("port", "8080", "preview: localhost port for Structurizr Lite")
	_ = fs.Parse(args[1:])
	cfg, _ := config.Load(*dir)
	dslPath := cfg.C4.DSL
	if dslPath == "" {
		dslPath = ".nugit/architecture/workspace.dsl"
	}
	if sub == "preview" {
		return c4Preview(*dir, dslPath, *port)
	}
	src, err := os.ReadFile(*dir + "/" + dslPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit c4 %s: %v\n", sub, err)
		return 1
	}
	m := c4.Parse(string(src))
	if sub == "gen-rules" {
		cfgYML := c4.GenArchLint(m)
		if *out != "" {
			if err := os.WriteFile(*out, []byte(cfgYML), 0o644); err != nil {
				fmt.Fprintf(os.Stderr, "nugit c4 gen-rules: %v\n", err)
				return 1
			}
			fmt.Printf("Wrote go-arch-lint config to %s (%d components).\n", *out, len(m.Components))
			return 0
		}
		fmt.Print(cfgYML)
		return 0
	}
	if sub == "export" {
		if *format != "icepanel" {
			fmt.Fprintf(os.Stderr, "nugit c4 export: unknown format %q (want: icepanel)\n", *format)
			return 2
		}
		data, err := json.MarshalIndent(icepanel.Transform(m), "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit c4 export: %v\n", err)
			return 1
		}
		if *out != "" {
			if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
				fmt.Fprintf(os.Stderr, "nugit c4 export: %v\n", err)
				return 1
			}
			fmt.Printf("Wrote IcePanel import payload to %s (%d objects, %d connections).\n",
				*out, len(m.Components)+1, len(m.Relationships))
			return 0
		}
		fmt.Println(string(data))
		return 0
	}
	switch *format {
	case "mermaid":
		fmt.Print(c4.Mermaid(m))
	default:
		fmt.Fprintf(os.Stderr, "nugit c4 render: unknown format %q\n", *format)
		return 2
	}
	return 0
}

// cmdLandscape renders the ORG-level landscape (ADR-0034) — a different
// artifact from the per-repo C4 model, resolved to the one authoritative source
// for this repo's view (local first, otherwise the single peer that declares
// one; two claimants is ambiguous and renders nothing, by design).
func cmdLandscape(args []string) int {
	if len(args) < 1 || args[0] != "render" {
		fmt.Fprintln(os.Stderr, "nugit landscape: usage: nugit landscape render [-C dir] [-format mermaid]")
		return 2
	}
	fs := flag.NewFlagSet("landscape render", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	format := fs.String("format", "mermaid", "mermaid")
	_ = fs.Parse(args[1:])
	if *format != "mermaid" {
		fmt.Fprintf(os.Stderr, "nugit landscape render: unknown format %q (want: mermaid)\n", *format)
		return 2
	}
	cfg, _ := config.Load(*dir)
	dirs := []c4.LandscapeDir{{Dir: *dir}}
	for _, p := range cfg.Peers {
		dirs = append(dirs, c4.LandscapeDir{Name: p.Name, Dir: p.Dir(*dir), Hub: p.Hub})
	}
	res := c4.ResolveLandscape(c4.LandscapeSourcesFromDirs(dirs))
	if len(res.Ambiguous) > 0 {
		fmt.Fprintf(os.Stderr, "nugit landscape render: peers %s each declare a landscape and this repo declares none; "+
			"exactly one must be authoritative (ADR-0011)\n", strings.Join(res.Ambiguous, ", "))
		return 1
	}
	if !res.Found {
		fmt.Fprintf(os.Stderr, "nugit landscape render: no %s here or in any configured peer\n", c4.LandscapePath)
		return 1
	}
	fmt.Print(c4.LandscapeMermaid(res.Landscape))
	return 0
}

// cmdObsidian (re)generates .nugit/INDEX.md so the corpus opens cleanly as an
// Obsidian vault — the no-sync editing surface for the knowledge layer.
func cmdObsidian(args []string) int {
	fs := flag.NewFlagSet("obsidian", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	_ = fs.Parse(args)
	md, err := obsidian.Generate(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit obsidian: %v\n", err)
		return 1
	}
	out := *dir + "/.nugit/INDEX.md"
	if err := os.WriteFile(out, []byte(md), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "nugit obsidian: %v\n", err)
		return 1
	}
	fmt.Printf("Wrote %s. Open the repo folder in Obsidian and start at INDEX.\n", out)
	return 0
}

// cmdDeploy runs the deterministic deployable-detector (SPEC-003): the container
// inventory derived from Dockerfiles + CMake install(RUNTIME), with confidence tiers
// and evidence — the ground truth the ADR-0012 bootstrap agent may not contradict.
func cmdDeploy(args []string) int {
	fs := flag.NewFlagSet("deploy", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	format := fs.String("format", "markdown", "output: markdown | json")
	_ = fs.Parse(args)
	containers, sum, err := deploy.Detect(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit deploy: %v\n", err)
		return 1
	}
	if *format == "json" {
		b, _ := json.MarshalIndent(map[string]any{"summary": sum, "containers": containers}, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	fmt.Printf("# Deployable containers: %d  (%d×HIGH-3, %d×HIGH-2, %d×NEEDS-AGENT)\n",
		sum.Containers, sum.High3, sum.High2, sum.NeedsAgent)
	fmt.Printf("_scanned %d Dockerfiles; excluded %d base/test; %d deploy-confirmed",
		sum.Dockerfiles, sum.BaseOrTest, sum.DeployConfirmed)
	if sum.FirstPartyRegistry != "" {
		fmt.Printf(" against %s (%d infra images excluded)", sum.FirstPartyRegistry, sum.InfraImages)
	}
	fmt.Print("_\n\n")
	fmt.Println("| container | lang | source | confidence | deployed | evidence |")
	fmt.Println("|---|---|---|---|---|---|")
	for _, c := range containers {
		dep := ""
		if c.DeployConfirmed {
			dep = "✓"
		}
		fmt.Printf("| %s | %s | %s | %s | %s | %s |\n",
			c.Name, c.Language, c.SourceDir, c.Confidence, dep, strings.Join(c.Evidence, "; "))
	}
	if len(sum.DeployedNotDetected) > 0 {
		fmt.Printf("\n_deployed first-party but not detected (agent's queue): %s_\n",
			strings.Join(sum.DeployedNotDetected, ", "))
	}
	return 0
}

// cmdModel emits the deterministic grounding the ADR-0012 bootstrap agent reasons over.
// `nugit model facts` — the deployable inventory + dependency edges + shared libs, as
// the ground truth the agent must not contradict when drafting workspace.dsl.
func cmdModel(args []string) int {
	if len(args) < 1 || args[0] != "facts" {
		fmt.Fprintln(os.Stderr, "nugit model: usage: nugit model facts [-C dir] [-format json|markdown]")
		return 2
	}
	fs := flag.NewFlagSet("model facts", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	format := fs.String("format", "json", "output: json | markdown")
	_ = fs.Parse(args[1:])
	b, err := modelfacts.Facts(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit model facts: %v\n", err)
		return 1
	}
	if *format == "markdown" {
		fmt.Printf("# Model grounding for %s\n\n", b.Repo)
		fmt.Printf("%d containers (%d×HIGH-3, %d×HIGH-2, %d×NEEDS-AGENT), %d dependency edges, %d shared libs.\n\n",
			b.Summary.Containers, b.Summary.High3, b.Summary.High2, b.Summary.NeedsAgent, len(b.Edges), len(b.Libs))
		fmt.Printf("_Agent: %s_\n", b.Instruction)
		return 0
	}
	out, _ := json.MarshalIndent(b, "", "  ")
	fmt.Println(string(out))
	return 0
}

// cmdDoctor runs the setup pre-flight (`nugit doctor`).
func cmdDoctor(args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	_ = fs.Parse(args)
	r := doctor.Run(*dir)
	for _, c := range r.Checks {
		mark := "✓"
		if !c.OK {
			mark = "✗"
			if c.Advisory {
				mark = "-" // advisory: informative, never gates
			}
		}
		fmt.Printf("  %s %s — %s\n", mark, c.Name, c.Detail)
	}
	if h := r.Health; h != nil {
		fmt.Printf("\n  store health: %d/100\n", h.Score)
		for _, reason := range h.Reasons {
			fmt.Printf("    - %s\n", reason)
		}
		fmt.Printf("  %s\n", h.CountsLine())
	}
	if !r.AllOK() {
		fmt.Println("\nSome checks failed. Run `nugit init` or fix the items above.")
		return 1
	}
	fmt.Println("\nnugit is set up correctly here.")
	return 0
}

// c4Preview launches Structurizr's local renderer against the model directory — a
// git-native C4 viewer: it renders workspace.dsl live, no cloud, no sync. Uses the
// maintained `structurizr/structurizr local` image (the old `structurizr/lite` is
// EOL). Falls back to printing the command when Docker isn't installed.
func c4Preview(dir, dslPath, port string) int {
	modelDir, err := filepath.Abs(filepath.Join(dir, filepath.Dir(dslPath)))
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit c4 preview: %v\n", err)
		return 1
	}
	if _, err := os.Stat(filepath.Join(modelDir, filepath.Base(dslPath))); err != nil {
		fmt.Fprintf(os.Stderr, "nugit c4 preview: no %s under %s — run from the nugit root or pass -C\n", filepath.Base(dslPath), modelDir)
		return 1
	}
	// The renderer serves the directory that contains workspace.dsl.
	dockerArgs := []string{"run", "--rm", "-p", port + ":8080", "-v", modelDir + ":/usr/local/structurizr", "structurizr/structurizr", "local"}
	if _, err := exec.LookPath("docker"); err != nil {
		fmt.Println("Docker not found. Start the Structurizr local renderer manually:")
		fmt.Printf("  docker %s\n", strings.Join(dockerArgs, " "))
		fmt.Println("…then open http://localhost:" + port + "  (binaries: https://docs.structurizr.com/local)")
		return 0
	}
	fmt.Printf("Starting Structurizr (local) → http://localhost:%s  (Ctrl-C to stop)\n", port)
	c := exec.Command("docker", dockerArgs...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "nugit c4 preview: %v\n", err)
		return 1
	}
	return 0
}

// cmdExport projects the knowledge store OUTBOUND as an external artifact
// (ADR-0027): today one format, `skillopt` — JSONL eval cases for a skill
// optimizer, so the benchmark corpus is a DERIVED artifact that regenerates
// with the store instead of a hand-mined snapshot that freezes.
//
// The JSONL goes to stdout (clean and pipeable); the tier/refusal summary goes
// to stderr, and -report writes the full per-object accounting as JSON.
func cmdExport(args []string) int {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	format := fs.String("format", "skillopt", "export format: skillopt | tasks")
	out := fs.String("o", "", "write the output to this file instead of stdout")
	minTier := fs.String("min-tier", "high-2", "lowest tier to emit: high-2 | high-3")
	peers := fs.Bool("peers", false, "span the corpus across configured peer/hub lessons (ADR-0035)")
	report := fs.String("report", "", "write the full JSON report to this file")
	branch := fs.String("branch", "", "tasks: target branch (default: origin/HEAD, origin/main, origin/master, main, master)")
	requireTests := fs.Bool("require-tests", false, "tasks: only tasks with hidden tests")
	allowMulti := fs.Bool("allow-multi", false, "tasks: keep multi-bead / tests-unrelated tasks, tagged, instead of skipping them (ADR-0045)")
	since := fs.String("since", "", "tasks: only solutions landed on/after this date (YYYY-MM-DD or RFC3339)")
	limit := fs.Int("limit", 0, "tasks: keep the N newest tasks (0 = all)")
	_ = fs.Parse(args)
	if *format == "tasks" {
		return exportTasks(*dir, *out, *report, *branch, *since, *limit, *requireTests, *allowMulti)
	}
	if *format != "skillopt" {
		fmt.Fprintf(os.Stderr, "nugit export: unknown format %q (want: skillopt | tasks)\n", *format)
		return 2
	}
	opt := skillopt.Options{RepoDir: *dir, MinTier: *minTier}
	if *peers {
		// Without -peers nothing reads a peer directory at all, which is what
		// keeps the default export byte-identical to the pre-federation one.
		cfg, cerr := config.Load(*dir)
		if cerr != nil {
			fmt.Fprintf(os.Stderr, "nugit export: %v\n", cerr)
			return 2
		}
		for _, p := range cfg.Peers {
			opt.Peers = append(opt.Peers, knowledge.PeerSource{Name: p.Name, Dir: p.Dir(*dir), Hub: p.Hub})
		}
		if len(opt.Peers) == 0 {
			fmt.Fprintln(os.Stderr, "nugit export: -peers given but no `peers:` are configured — exporting the local store only")
		}
	}
	cases, rep, err := skillopt.Export(opt)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit export: %v\n", err)
		return 2
	}
	w := os.Stdout
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit export: %v\n", err)
			return 1
		}
		defer f.Close()
		w = f
	}
	if err := skillopt.WriteJSONL(w, cases); err != nil {
		fmt.Fprintf(os.Stderr, "nugit export: %v\n", err)
		return 1
	}
	if *report != "" {
		b, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(*report, append(b, '\n'), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "nugit export: %v\n", err)
			return 1
		}
	}
	fmt.Fprint(os.Stderr, rep.SummaryLines())
	return 0
}

// exportTasks is `nugit export -format tasks` (ADR-0044): replay benchmark
// tasks mined from closed beads joined to the commits that implemented them.
// The JSON array goes to stdout (or -o); the counts-by-reason summary to stderr.
func exportTasks(dir, out, report, branch, since string, limit int, requireTests, allowMulti bool) int {
	opt := replay.Options{RepoDir: dir, Branch: branch, Limit: limit, RequireTests: requireTests, AllowMulti: allowMulti}
	if since != "" {
		t, err := time.Parse("2006-01-02", since)
		if err != nil {
			if t, err = time.Parse(time.RFC3339, since); err != nil {
				fmt.Fprintf(os.Stderr, "nugit export: -since %q: want YYYY-MM-DD or RFC3339\n", since)
				return 2
			}
		}
		opt.Since = t
	}
	tasks, rep, err := replay.Export(opt)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit export: %v\n", err)
		return 2
	}
	w := os.Stdout
	if out != "" {
		f, err := os.Create(out)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit export: %v\n", err)
			return 1
		}
		defer f.Close()
		w = f
	}
	if err := replay.WriteJSON(w, tasks); err != nil {
		fmt.Fprintf(os.Stderr, "nugit export: %v\n", err)
		return 1
	}
	if report != "" {
		b, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(report, append(b, '\n'), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "nugit export: %v\n", err)
			return 1
		}
	}
	fmt.Fprint(os.Stderr, rep.Summary())
	return 0
}

// cmdExplain prints the rationale + remediation for a consistency check.
func cmdExplain(args []string) int {
	if len(args) == 0 {
		fmt.Println("consistency checks (nugit explain <check>):")
		for _, c := range consistency.AllChecks() {
			fmt.Printf("  %s\n", c)
		}
		fmt.Println("topics:")
		for _, tp := range consistency.AllTopics() {
			fmt.Printf("  %s\n", tp)
		}
		return 0
	}
	s, ok := consistency.Explain(args[0])
	if !ok {
		fmt.Fprintf(os.Stderr, "nugit explain: unknown check %q (try `nugit explain`)\n", args[0])
		return 2
	}
	fmt.Printf("%s\n\n%s\n", args[0], s)
	return 0
}

func cmdDistill(args []string) int {
	fs := flag.NewFlagSet("distill", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	base := fs.String("base", "HEAD~1", "base ref")
	head := fs.String("head", "HEAD", "head ref")
	min := fs.Int("min-recur", 1, "min recurrences for a lone learned: to promote (decision-bearing commits always promote; ADR-0018)")
	status := fs.String("status", "proposed", "minted status: proposed | ratified")
	_ = fs.Parse(args)
	res, err := distill.Distill(distill.Options{RepoDir: *dir, Base: *base, Head: *head, MinRecur: *min, Status: *status})
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit distill: %v\n", err)
		return 1
	}
	for _, p := range res.Decisions {
		fmt.Printf("  promoted decision  %s\n", p)
	}
	for _, p := range res.Lessons {
		fmt.Printf("  promoted lesson    %s\n", p)
	}
	if len(res.Decisions) == 0 && len(res.Lessons) == 0 {
		fmt.Printf("Nothing to promote (%d already in the store).\n", res.Skipped)
	} else if *status == "ratified" {
		fmt.Printf("\nPromoted %d decision(s), %d lesson(s). Review and commit them with the PR.\n", len(res.Decisions), len(res.Lessons))
	} else {
		fmt.Printf("\nPromoted %d decision(s), %d lesson(s) as proposed. Review, commit with the PR, then ratify with 'nugit ratify <id>'.\n", len(res.Decisions), len(res.Lessons))
	}
	return 0
}

// cmdRatify promotes proposed knowledge objects into the ratified corpus
// (ADR-0016): a surgical one-line status edit per object, or -list to show
// what's pending.
func cmdRatify(args []string) int {
	fs := flag.NewFlagSet("ratify", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	list := fs.Bool("list", false, "list proposed objects pending ratification")
	_ = fs.Parse(args)
	if *list {
		l, err := ratify.List(*dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit ratify: %v\n", err)
			return 1
		}
		if len(l.Pending) == 0 && len(l.Duplicates) == 0 {
			fmt.Println("Nothing pending — no proposed objects in the store.")
			return 0
		}
		if len(l.Pending) == 0 {
			fmt.Println("Nothing pending — no proposed objects in the store.")
		}
		for _, o := range l.Pending {
			fmt.Printf("  %-14s %-9s %s  %s\n", o.ID, o.Type, o.Created.Format("2006-01-02"), o.Path)
		}
		// A duplicated id is shown even when its other half is not a candidate:
		// `nugit ratify <id>` refuses on it, so hiding it would leave the operator
		// with an error and no second file to look at (ADR-0039).
		if len(l.Duplicates) > 0 {
			fmt.Printf("\n%d ambiguous id(s) — `nugit ratify <id>` refuses until each record has its own id:\n", len(l.Duplicates))
			for _, d := range l.Duplicates {
				fmt.Printf("  %-14s %d files: %s\n", d.QualifiedID(), len(d.Paths), strings.Join(d.Paths, ", "))
			}
			fmt.Println("\nSee `nugit explain duplicate-knowledge-id`.")
			return 1
		}
		return 0
	}
	ids := fs.Args()
	if len(ids) == 0 {
		fmt.Fprintln(os.Stderr, "nugit ratify: usage: nugit ratify [-C dir] (-list | <id>...)")
		return 2
	}
	code := 0
	for _, id := range ids {
		res, err := ratify.Ratify(*dir, id)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit ratify: %v\n", err)
			code = 1
			continue
		}
		fmt.Printf("  ratified %s  %s -> %s  (%s)\n", res.ID, res.From, res.To, res.Path)
	}
	if code == 0 && len(ids) > 0 {
		fmt.Println("\nCommit the change with the PR — ratification lands via review (ADR-0011).")
	}
	return code
}

// cmdReinforce mints an append-only reinforcement of a live knowledge object
// whose failure class recurred (ADR-0019): a new file with a new id and a
// `reinforces:` edge — the target is never mutated (ADR-0003).
func cmdReinforce(args []string) int {
	fs := flag.NewFlagSet("reinforce", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	text := fs.String("text", "", "the reinforcement insight — what the recurrence taught (required)")
	kw := fs.String("keywords", "", "comma-separated keywords that widen retrieval of the target")
	status := fs.String("status", "proposed", "minted status: proposed | ratified")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "nugit reinforce: usage: nugit reinforce [-C dir] -text \"…\" [-keywords a,b] [-status proposed|ratified] <id>")
		return 2
	}
	var kws []string
	for _, k := range strings.Split(*kw, ",") {
		if k = strings.TrimSpace(k); k != "" {
			kws = append(kws, k)
		}
	}
	res, err := reinforce.Reinforce(reinforce.Options{
		RepoDir: *dir, ID: fs.Arg(0), Text: *text, Keywords: kws, Status: *status,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit reinforce: %v\n", err)
		return 1
	}
	fmt.Printf("  reinforced %s  ->  %s (%s)\n", res.Target, res.ID, res.Path)
	if *status == "ratified" {
		fmt.Println("\nCommit the new file with the PR — the target object is untouched (ADR-0019).")
	} else {
		fmt.Println("\nCommit the new file with the PR, then promote it with `nugit ratify " + res.ID + "` — the target object is untouched (ADR-0019).")
	}
	return 0
}

// cmdPromote copies a ratified local record into the org hub's checkout so it
// can become org-wide knowledge (ADR-0035). It writes exactly one file into the
// hub's working tree and stops: no commit, no push, no network, no git in the
// hub at all. The hub owner reviews the dirty file and opens the PR there.
func cmdPromote(args []string) int {
	fs := flag.NewFlagSet("promote", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	to := fs.String("to", "", "destination peer name (default: the configured org.hub)")
	force := fs.Bool("force", false, "overwrite an occupied path / override the near-duplicate refusal")
	dry := fs.Bool("dry-run", false, "print what would be written, and where, without writing it")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "nugit promote: usage: nugit promote [-C dir] [-to peer] [-force] [-dry-run] <id>")
		return 2
	}
	res, err := promote.Promote(promote.Options{
		RepoDir: *dir, ID: fs.Arg(0), To: *to, Force: *force, DryRun: *dry,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit promote: %v\n", err)
		return 1
	}
	if res.DryRun {
		fmt.Printf("Would write %s into hub %q (%s)\n\n", res.DestPath, res.Hub, res.HubDir)
		fmt.Print(res.Content)
		fmt.Printf("\n(dry run — nothing was written)\n")
		return 0
	}
	verb := "wrote"
	if res.Overwrote {
		verb = "overwrote"
	}
	fmt.Printf("  %s %s  in hub %q (%s)\n", verb, res.DestPath, res.Hub, res.HubDir)
	fmt.Printf("  %-12s %s -> proposed\n", "status", res.Kind)
	fmt.Printf("  %-12s origin_repo: %s, commit: %s\n", "provenance", res.OriginRepo, short12(res.Commit))
	for _, d := range res.DanglingEdges {
		fmt.Printf("  note        cites %s, which the hub does not hold — the id is never rewritten (ADR-0001); provenance says where to find it\n", d)
	}
	fmt.Printf("\nNothing was committed, pushed, or fetched — nugit did not run git in the hub.\n")
	fmt.Printf("In %s: review the new file, commit it, and open the PR. The hub owner ratifies with `nugit ratify %s`.\n", res.HubDir, res.ID)
	return 0
}

// short12 abbreviates a sha for display without hiding that one is missing.
func short12(sha string) string {
	if sha == "" {
		return "(none)"
	}
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// cmdRemember writes (or lists) ephemeral working-memory notes in .nugit-local/.
func cmdRemember(args []string) int {
	fs := flag.NewFlagSet("remember", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	text := fs.String("text", "", "the note to remember (required unless -list)")
	kind := fs.String("kind", "note", "note | lesson | decision")
	scope := fs.String("scope", "", "component scope")
	kw := fs.String("keywords", "", "comma-separated keywords")
	list := fs.Bool("list", false, "list recent entries instead of writing")
	n := fs.Int("n", 20, "how many to list")
	_ = fs.Parse(args)
	if *list {
		for _, e := range localmem.Recent(*dir, *n) {
			fmt.Printf("  [%s] %s: %s\n", e.Time, e.Kind, e.Text)
		}
		return 0
	}
	if strings.TrimSpace(*text) == "" {
		fmt.Fprintln(os.Stderr, "nugit remember: -text is required (or -list)")
		return 2
	}
	var kws []string
	for _, k := range strings.Split(*kw, ",") {
		if k = strings.TrimSpace(k); k != "" {
			kws = append(kws, k)
		}
	}
	if err := localmem.Append(*dir, localmem.Entry{Kind: *kind, Text: *text, Scope: *scope, Keywords: kws}); err != nil {
		fmt.Fprintf(os.Stderr, "nugit remember: %v\n", err)
		return 1
	}
	fmt.Println("Remembered (ephemeral, .nugit-local/ — gitignored). Promote durable items via a commit trailer + `nugit distill`.")
	return 0
}

func cmdHook(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "nugit hook: usage: nugit hook commit-msg <file> | nugit hook pre-edit | nugit hook session-start | nugit hook evidence")
		return 2
	}
	switch args[0] {
	case "commit-msg":
		fs := flag.NewFlagSet("hook commit-msg", flag.ContinueOnError)
		dir := fs.String("C", ".", "nugit root (relative to the git toplevel)")
		if fs.Parse(args[1:]) != nil {
			return 0 // never block a commit on a flag parse error
		}
		rest := fs.Args()
		if len(rest) < 1 {
			fmt.Fprintln(os.Stderr, "nugit hook commit-msg: missing message file")
			return 2
		}
		// ADR-0048: name the branch's claimed objective on the commit. Runs
		// whatever the capture mode, because it is not capture: it is what
		// the PR view frames the change with. Any failure leaves the message.
		claim.StampFile(*dir, rest[0], os.Stderr)
		// ADR-0056: stamp how the commit was verified, from the session's
		// evidence, and under verify.gate: enforce stop an unverified commit
		// that gives no reason. Runs whatever the capture mode: it is not
		// capture. It only returns non-zero on a deliberate block.
		if code := verify.CommitMsg(*dir, rest[0], os.Stderr, verify.Options{}); code != 0 {
			return code
		}
		// The capture mode is governed (ADR-0055): read from origin's default
		// branch, so a branch cannot switch its own commit gate off.
		cfg, _ := editgate.LocalConfig(*dir)
		if cfg.Capture.CommitMsg == "off" {
			return 0
		}
		b, err := os.ReadFile(rest[0])
		if err != nil {
			return 0 // never block a commit on a hook read error
		}
		// the body is everything after the subject line
		msg := string(b)
		body := msg
		if i := strings.IndexByte(msg, '\n'); i >= 0 {
			body = msg[i+1:]
		}
		warns := trailers.Validate(trailers.Parse(body))
		for _, w := range warns {
			fmt.Fprintf(os.Stderr, "nugit: %s\n", w)
		}
		if len(warns) > 0 && cfg.Capture.CommitMsg == "block" {
			fmt.Fprintln(os.Stderr, "nugit: commit blocked (capture.commit_msg: block). Fix the trailer or remove the block.")
			return 1
		}
		// ADR-0023: in nudge mode, prompt for capture when the staged change is
		// significant and the message has no trailer block. ForStagedCommit is
		// silent (returns "") in every other mode and on any internal error —
		// the nudge never blocks and never slows a commit.
		if txt := nudge.ForStagedCommit(*dir, msg, cfg); txt != "" {
			fmt.Fprint(os.Stderr, txt)
		}
		return 0 // warn/nudge mode: advise, don't block
	case "pre-edit":
		// ADR-0042: a Claude Code PreToolUse hook. It must never break an edit:
		// a flag error, unreadable stdin, or any internal failure exits 0 with
		// nothing printed — which Claude Code treats as "no opinion".
		fs := flag.NewFlagSet("hook pre-edit", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		dir := fs.String("C", ".", "nugit root (relative to the git toplevel)")
		if fs.Parse(args[1:]) != nil {
			return 0
		}
		if out := editgate.PreEdit(os.Stdin, editgate.Options{NugitDir: *dir}); out != nil {
			fmt.Println(string(out))
		}
		return 0
	case "evidence":
		// ADR-0056: a Claude Code PostToolUse / UserPromptSubmit hook. It
		// records and never answers: no stdout, exit 0, whatever happens.
		fs := flag.NewFlagSet("hook evidence", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		dir := fs.String("C", ".", "nugit root")
		if fs.Parse(args[1:]) != nil {
			return 0
		}
		verify.Evidence(os.Stdin, verify.Options{NugitDir: *dir})
		return 0
	case "session-start":
		// ADR-0048: a Claude Code SessionStart hook. Like pre-edit it can never
		// break a session: any failure prints nothing and exits 0.
		fs := flag.NewFlagSet("hook session-start", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		dir := fs.String("C", ".", "nugit root")
		if fs.Parse(args[1:]) != nil {
			return 0
		}
		// The hook JSON. The digest needs only the repo; a compact or clear
		// source also ends the session's context cover (ADR-0054).
		in, _ := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		editgate.SessionStart(in, editgate.Options{NugitDir: *dir})
		if out := sessionStartOutput(*dir); out != nil {
			fmt.Println(string(out))
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "nugit hook: unknown hook %q\n", args[0])
		return 2
	}
}

// sessionStartOutput is the SessionStart hook's JSON, or nil when there is
// nothing to say (no .nugit/ store) or anything fails.
func sessionStartOutput(dir string) (out []byte) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	text := claim.Digest(dir)
	if text == "" {
		return nil
	}
	b, err := json.Marshal(map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName":     "SessionStart",
		"additionalContext": text,
	}})
	if err != nil {
		return nil
	}
	return b
}

// cmdObjective shows or claims the objective this branch's session works
// toward (ADR-0048).
func cmdObjective(args []string) int {
	sub := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("objective", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	force := fs.Bool("force", false, "with claim: replace the branch's existing objective, or claim a bead with open questions")
	_ = fs.Parse(args)
	switch sub {
	case "":
		cur := claim.Resolve(*dir)
		if cur.Branch == "" {
			fmt.Println("HEAD is detached: no objective.")
			return 0
		}
		if cur.Objective == "" {
			fmt.Printf("%s: no objective. Claim one with `nugit objective claim <bead-id>`.\n", cur.Branch)
			return 0
		}
		st, _ := beads.ReadDir(*dir)
		bead := claim.Lookup(st, cur.Objective)
		desc := "not in the plan store"
		if bead.Found {
			desc = bead.Title + " (" + bead.Status + ")"
		}
		fmt.Printf("%s: %s — %s [from %s]\n", cur.Branch, cur.Objective, desc, cur.Source)
		for _, q := range bead.Questions {
			fmt.Printf("  open question: %s\n", q)
		}
		return 0
	case "claim":
		if fs.NArg() != 1 {
			fmt.Fprintln(os.Stderr, "nugit objective claim: usage: nugit objective claim [-force] <bead-id>")
			return 2
		}
		c, err := claim.Add(*dir, fs.Arg(0), *force)
		var oq *claim.OpenQuestionsError
		if errors.As(err, &oq) {
			fmt.Fprintf(os.Stderr, "nugit objective claim: %v\n", err)
			for _, q := range oq.Questions {
				fmt.Fprintf(os.Stderr, "  - %s\n", q)
			}
			return 1
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit objective claim: %v\n", err)
			return 1
		}
		st, _ := beads.ReadDir(*dir)
		if bead := claim.Lookup(st, c.Objective); bead.Found {
			fmt.Printf("%s works toward %s — %s (%s).\n", c.Branch, c.Objective, bead.Title, bead.Status)
		} else {
			fmt.Printf("%s works toward %s. It is not in .beads/ yet: create or export it in this PR so the PR view can show it.\n", c.Branch, c.Objective)
		}
		fmt.Println("The commit-msg hook now adds `objective: " + c.Objective + "` to each commit on this branch.")
		if c.OpenQuestions > 0 {
			fmt.Printf("Claimed with %d open question(s) (-force); answer them in the bead before the PR closes it.\n", c.OpenQuestions)
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "nugit objective: unknown subcommand %q (want: claim)\n", sub)
		return 2
	}
}

// cmdOrphans reports stalled objectives, stopped sessions, stray branches
// and unrecorded notes (ADR-0048 phase 3). Read-only; always exits 0 once the
// report is built, because it informs a decision rather than gating one.
func cmdOrphans(args []string) int {
	fs := flag.NewFlagSet("orphans", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	base := fs.String("base", "", "default branch ref (default: origin's HEAD, e.g. origin/main)")
	days := fs.Int("days", 7, "quiet for this many days or more counts as orphaned")
	format := fs.String("format", "markdown", "markdown | json")
	noSessions := fs.Bool("no-sessions", false, "do not ask agent-deck for session state")
	_ = fs.Parse(args)
	in, err := orphans.Gather(*dir, orphans.Options{
		Base: *base, Stale: time.Duration(*days) * 24 * time.Hour, NoSessions: *noSessions,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit orphans: %v\n", err)
		return 1
	}
	rep := orphans.Compute(in)
	switch *format {
	case "json":
		b, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit orphans: %v\n", err)
			return 1
		}
		fmt.Println(string(b))
	case "markdown":
		fmt.Print(orphans.Markdown(rep))
	default:
		fmt.Fprintf(os.Stderr, "nugit orphans: unknown -format %q (want markdown or json)\n", *format)
		return 2
	}
	return 0
}

// cmdNotion publishes the knowledge corpus OUTBOUND to a Notion database (ADR-0011).
// -dry-run (or a missing NOTION_TOKEN) prints the request bodies instead of POSTing.
func cmdNotion(args []string) int {
	if len(args) < 1 || args[0] != "publish" {
		fmt.Fprintln(os.Stderr, "nugit notion: usage: nugit notion publish -database <id> [-dry-run] [-C dir]")
		return 2
	}
	fs := flag.NewFlagSet("notion publish", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	database := fs.String("database", "", "target Notion database id (required)")
	dry := fs.Bool("dry-run", false, "print the request bodies instead of publishing")
	_ = fs.Parse(args[1:])
	if *database == "" {
		fmt.Fprintln(os.Stderr, "nugit notion publish: -database is required")
		return 2
	}
	docs, err := notion.CollectDocs(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit notion publish: %v\n", err)
		return 1
	}
	token := os.Getenv("NOTION_TOKEN")
	if *dry || token == "" {
		if token == "" && !*dry {
			fmt.Fprintln(os.Stderr, "NOTION_TOKEN not set — dry run (request bodies only):")
		}
		for _, d := range docs {
			body, _ := json.MarshalIndent(notion.CreateBody(*database, d), "", "  ")
			fmt.Printf("# %s — POST /v1/pages\n%s\n\n", d.GitID, string(body))
		}
		fmt.Printf("(%d knowledge object(s) would be upserted into database %s)\n", len(docs), *database)
		return 0
	}
	res, err := notion.Publish(token, *database, docs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit notion publish: %v\n", err)
		return 1
	}
	fmt.Printf("Published to Notion: %d created, %d updated.\n", res.Created, res.Updated)
	for _, e := range res.Errors {
		fmt.Fprintf(os.Stderr, "  error: %s\n", e)
	}
	if len(res.Errors) > 0 {
		return 1
	}
	return 0
}

func cmdMCP(args []string) int {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	_ = fs.Parse(args)
	if err := mcp.Serve(*dir, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "nugit mcp: %v\n", err)
		return 1
	}
	return 0
}

func cmdContext(args []string) int {
	fs := flag.NewFlagSet("context", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	path := fs.String("path", "", "file or dir the agent is operating on (required)")
	task := fs.String("task", "", "task description for keyword matching")
	budget := fs.Int("budget", 0, "token budget (default 4000)")
	format := fs.String("format", "markdown", "output: markdown|json")
	_ = fs.Parse(args)
	if *path == "" {
		fmt.Fprintln(os.Stderr, "nugit context: -path is required")
		return 2
	}
	b, err := retrieval.Context(retrieval.Options{
		RepoDir: *dir, Path: *path, Task: *task, BudgetTokens: *budget,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit context: %v\n", err)
		return 1
	}
	// Best-effort local usage log; a logging failure must never fail retrieval.
	_ = usagelog.Log(*dir, "cli", *task, b)
	switch *format {
	case "json":
		out, err := json.MarshalIndent(b, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit context: %v\n", err)
			return 1
		}
		fmt.Println(string(out))
	default:
		fmt.Print(b.Markdown())
	}
	return 0
}

func cmdStats(args []string) int {
	fs := flag.NewFlagSet("stats", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	since := fs.String("since", "", "window: a duration (e.g. 168h) or a date (YYYY-MM-DD); default all")
	format := fs.String("format", "markdown", "output: markdown|json")
	rules := fs.Bool("rules", false, "report rule hygiene instead: lessons and checklist items unused, pointing at gone paths, or never fired (ADR-0058)")
	days := fs.Int("days", 90, "with -rules: the unused window in days")
	reviewers := fs.Bool("reviewers", false, "report reverts per month instead: merged changes, reverts and a size-matched clean set, from the ref's first-parent history (ADR-0059)")
	months := fs.Int("months", 6, "with -reviewers: the window in calendar months, counting the tip's")
	ref := fs.String("ref", "", "with -reviewers: the branch to read (default: origin's default branch)")
	asJSON := fs.Bool("json", false, "shorthand for -format json")
	_ = fs.Parse(args)
	if *asJSON {
		*format = "json"
	}

	if *reviewers {
		rep, err := reverts.Run(reverts.Options{RepoDir: *dir, Ref: *ref, Months: *months})
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit stats -reviewers: %v\n", err)
			return 1
		}
		if *format == "json" {
			out, err := json.MarshalIndent(rep, "", "  ")
			if err != nil {
				fmt.Fprintf(os.Stderr, "nugit stats: %v\n", err)
				return 1
			}
			fmt.Println(string(out))
			return 0
		}
		fmt.Print(rep.Markdown())
		return 0
	}

	if *rules {
		rep, err := hygiene.Run(hygiene.Options{RepoDir: *dir, Days: *days})
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit stats: %v\n", err)
			return 1
		}
		if *format == "json" {
			out, err := json.MarshalIndent(rep, "", "  ")
			if err != nil {
				fmt.Fprintf(os.Stderr, "nugit stats: %v\n", err)
				return 1
			}
			fmt.Println(string(out))
			return 0
		}
		fmt.Print(rep.Markdown())
		return 0
	}

	var cutoff time.Time
	if *since != "" {
		if d, err := time.ParseDuration(*since); err == nil {
			cutoff = time.Now().UTC().Add(-d)
		} else if t, err := time.Parse("2006-01-02", *since); err == nil {
			cutoff = t
		} else {
			fmt.Fprintf(os.Stderr, "nugit stats: -since must be a duration (168h) or date (YYYY-MM-DD), got %q\n", *since)
			return 2
		}
	}
	records, err := usagelog.Read(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit stats: %v\n", err)
		return 1
	}
	s := usagelog.Aggregate(records, cutoff)
	switch *format {
	case "json":
		out, err := json.MarshalIndent(s, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit stats: %v\n", err)
			return 1
		}
		fmt.Println(string(out))
	default:
		fmt.Print(s.Markdown())
	}
	return 0
}

func cmdPRRender(args []string) int {
	fs := flag.NewFlagSet("pr-render", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	base := fs.String("base", "HEAD~1", "base ref / target branch")
	head := fs.String("head", "HEAD", "head ref")
	format := fs.String("format", "markdown", "output format: markdown|check-run|json")
	failOn := fs.String("fail-on", "", "exit non-zero at severity: fail|warn|none (default from config.yml, else fail)")
	withOverlap := fs.Bool("overlap", false, "add the open work that overlaps this PR (ADR-0065; never a finding)")
	_ = fs.Parse(args)

	// ADR-0026: remember whether -fail-on was explicit — an explicit flag weaker
	// than config is honored, but the report must surface the downgrade.
	explicitFailOn := *failOn
	validFailOn := func(v string) bool { return v == "fail" || v == "warn" || v == "none" }
	if explicitFailOn != "" && !validFailOn(explicitFailOn) {
		fmt.Fprintf(os.Stderr, "nugit: unknown -fail-on %q (want fail|warn|none)\n", explicitFailOn)
		return 2
	}

	rep, err := engine.BuildReport(engine.Options{RepoDir: *dir, Base: *base, Head: *head, FailOnFlag: explicitFailOn})
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit: %v\n", err)
		return 1
	}

	// The open work beside this PR (ADR-0065) is read after the report is
	// built and only added to it: it never reaches a finding, the
	// significance class or the exit code, and a failure to read it is a
	// warning on stderr, never a failed render.
	if *withOverlap {
		if v, err := prOverlap(*dir, *base, *head, rep.HeadModel); err != nil {
			fmt.Fprintf(os.Stderr, "nugit pr-render: open work not read: %v\n", err)
		} else {
			rep.Overlap = &v
		}
	}

	// An unset -fail-on takes the GOVERNING pr_render.fail_on (ADR-0055): the
	// target's value, never the checkout's, which in CI is the PR's own tree.
	if *failOn == "" {
		*failOn = rep.FailOn
	}
	if !validFailOn(*failOn) {
		fmt.Fprintf(os.Stderr, "nugit: unknown pr_render.fail_on %q in config.yml (want fail|warn|none)\n", *failOn)
		return 2
	}

	switch *format {
	case "markdown":
		fmt.Print(render.Markdown(rep))
	case "check-run":
		b, err := render.CheckRunJSON(rep)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit: %v\n", err)
			return 1
		}
		fmt.Println(string(b))
	case "json":
		b, err := render.StructuredJSON(rep)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit: %v\n", err)
			return 1
		}
		fmt.Println(string(b))
	default:
		fmt.Fprintf(os.Stderr, "nugit: unknown format %q\n", *format)
		return 2
	}

	return exitCode(rep, *failOn)
}

// exitCode maps findings onto a process exit code per the -fail-on policy.
func exitCode(rep model.Report, failOn string) int {
	switch failOn {
	case "none":
		return 0
	case "warn":
		if c := render.Conclusion(rep); c == "failure" || c == "neutral" {
			return 1
		}
	default: // "fail"
		if render.Conclusion(rep) == "failure" {
			return 1
		}
	}
	return 0
}

// cmdPlan is the plan-store surface: `check` lints a committed store the way
// pr-render reads it, `normalize` rewrites it into a form concurrent agents can
// merge. Both exist because the store is nugit's ONLY input it does not own the
// format of — everything the reader silently tolerates is a step that quietly
// fails to render, and every repo that noticed ended up reimplementing these
// rules in a shell script against this package's internals.
func cmdPlan(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: nugit plan <check|normalize> [flags]")
		return 2
	}
	switch args[0] {
	case "check":
		return cmdPlanCheck(args[1:])
	case "normalize":
		return cmdPlanNormalize(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "nugit plan: unknown subcommand %q (want check|normalize)\n", args[0])
		return 2
	}
}

func cmdPlanCheck(args []string) int {
	fs := flag.NewFlagSet("plan check", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	ref := fs.String("ref", "HEAD", "git ref to read the store at (\"\" reads the working tree)")
	failOn := fs.String("fail-on", "fail", "exit non-zero on: fail | warn | none")
	_ = fs.Parse(args)

	var st beads.Store
	var err error
	if *ref == "" {
		st, err = beads.ReadDir(*dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit plan check: %v\n", err)
			return 1
		}
	} else {
		repo := gitutil.Repo{Dir: *dir}
		var ok bool
		st, ok = beads.Read(repo, *ref, repo.Prefix())
		if !ok {
			fmt.Printf("no plan store at %s — nothing to check\n", *ref)
			return 0
		}
	}

	plans := st.Plans()
	fmt.Printf("%d step(s) across %d plan(s) in %d file(s)\n", len(st.Issues), len(plans), len(st.Files))
	for _, p := range plans {
		var done, live, rest int
		for _, it := range st.Issues {
			if it.Plan != p {
				continue
			}
			switch {
			case beads.IsDone(it.Status):
				done++
			case beads.IsActive(it.Status):
				live++
			default:
				rest++
			}
		}
		fmt.Printf("  %-24s %d done, %d in flight, %d remaining\n", p, done, live, rest)
	}

	findings := beads.Lint(st)
	worst := 0
	fmt.Println()
	for _, f := range findings {
		mark := map[model.Severity]string{model.SevFail: "✗", model.SevWarn: "!", model.SevInfo: "-"}[f.Severity]
		fmt.Printf("  %s [%s] %s\n      %s\n", mark, f.Severity, f.Title, f.Detail)
		if r := sevRankCLI(f.Severity); r > worst {
			worst = r
		}
	}
	if len(findings) == 0 {
		fmt.Println("  no findings — the store renders as written.")
		return 0
	}
	fmt.Printf("\n%d finding(s)\n", len(findings))
	if worst >= sevThresholdCLI(*failOn) {
		return 1
	}
	return 0
}

func sevRankCLI(s model.Severity) int {
	switch s {
	case model.SevFail:
		return 2
	case model.SevWarn:
		return 1
	}
	return 0
}

func sevThresholdCLI(failOn string) int {
	switch strings.ToLower(strings.TrimSpace(failOn)) {
	case "none":
		return 99
	case "warn":
		return 1
	default:
		return 2
	}
}

// printIDs lists a merge category, compactly: a database far behind main can
// hold back hundreds of beads, and the count is what matters.
func printIDs(what string, ids []string) {
	if len(ids) == 0 {
		return
	}
	const show = 8
	list := ids
	more := ""
	if len(list) > show {
		list, more = list[:show], fmt.Sprintf(" … +%d", len(ids)-show)
	}
	fmt.Printf("            %d %s: %s%s\n", len(ids), what, strings.Join(list, ", "), more)
}

// exportScope decides which plans a merged export may change (ADR-0061), and
// says so in one line. The bd database is shared by every session of a clone,
// so a session's export carries every session's unexported edits unless it is
// limited to the plan its own objective belongs to. -plans widens that for a
// PR that spans plans; "all", or no known objective, is the unscoped merge.
func exportScope(dir, ref string, plans []string, committed, fresh beads.Store) (beads.Scope, string) {
	var extra []string
	for _, p := range plans {
		for _, name := range strings.Split(p, ",") {
			if name = strings.TrimSpace(name); name == "all" {
				return nil, "  scope   every plan (-plans all)"
			} else if name != "" {
				extra = append(extra, name)
			}
		}
	}
	scope := beads.Scope{}
	var why []string
	notScoped := "no objective for this branch"
	if cur := claim.Resolve(dir); cur.Objective != "" {
		if plan, found := beads.PlanOf(cur.Objective, committed, fresh); found {
			scope[plan] = true
			from := map[claim.Source]string{
				claim.FromClaim:      "claimed",
				claim.FromCommits:    "named by the branch's commits",
				claim.FromBranchName: "named by the branch",
			}[cur.Source]
			why = append(why, fmt.Sprintf("objective %s, %s", cur.Objective, from))
		} else {
			notScoped = fmt.Sprintf("objective %s is in neither store", cur.Objective)
		}
	}
	for _, p := range extra {
		scope[p] = true
	}
	if len(extra) > 0 {
		why = append(why, "-plans")
	}
	if len(scope) == 0 {
		return nil, fmt.Sprintf("  scope   not scoped (%s): every plan the database changed is exported; claim one with `nugit objective claim <bead>`, or pass -plans", notScoped)
	}
	return scope, fmt.Sprintf("  scope   %s (%s); every other plan is written as %s has it",
		strings.Join(scope.List(), ", "), strings.Join(why, "; "), ref)
}

func cmdPlanNormalize(args []string) int {
	fs := flag.NewFlagSet("plan normalize", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	write := fs.Bool("write", false, "write the files (default: report what would change)")
	split := fs.Bool("split", false, "shard the store into .beads/plans/<plan>.jsonl, one file per plan")
	perBead := fs.Bool("per-bead", false, "with -split: one file per bead, .beads/plans/<plan>/<bead>.jsonl, so PRs that change different beads never conflict (ADR-0067); kept by default once the store uses it")
	merge := fs.String("merge", "", "with -split: fold in the store committed at this ref, so a database behind it cannot revert it (ADR-0047)")
	mergeBase := fs.String("merge-base", "", "with -merge: the base of the three-way merge, which -write replaces with the next export's base (a missing file means no base; ADR-0064)")
	var plans stringList
	fs.Var(&plans, "plans", "with -merge: also export these plans, comma-separated and repeatable; \"all\" exports every plan (default: only the plan of the branch's objective, ADR-0061)")
	_ = fs.Parse(args)
	if *perBead && !*split {
		fmt.Fprintln(os.Stderr, "nugit plan normalize: -per-bead needs -split")
		return 2
	}
	if len(plans) > 0 && *merge == "" {
		fmt.Fprintln(os.Stderr, "nugit plan normalize: -plans needs -merge (the other plans are written as that ref has them)")
		return 2
	}

	st, err := beads.ReadDir(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit plan normalize: %v\n", err)
		return 1
	}
	var nextBase []byte // with -merge-base: what -write saves there for the next export
	if *merge != "" {
		if !*split {
			fmt.Fprintln(os.Stderr, "nugit plan normalize: -merge needs -split (it writes beads back to their committed shards)")
			return 2
		}
		committed, ok := beads.Read(gitutil.Repo{Dir: *dir}, *merge, "")
		// A store committed per bead stays per bead: an export that left the
		// flag off must not fold it back into per-plan files (ADR-0067).
		*perBead = *perBead || committed.PerBead()
		if !ok {
			fmt.Fprintf(os.Stderr, "nugit plan normalize: no plan store at %s; nothing to merge\n", *merge)
			nextBase = beads.NextBase(st, beads.Store{}, nil, nil)
		} else {
			// The base is what this database last shared with the committed
			// store, as the last -write saved it (ADR-0064). Without one (first
			// run, or a deleted file) Merge falls back to timestamps.
			var base []beads.Issue
			if *mergeBase != "" {
				if src, err := os.ReadFile(*mergeBase); err == nil {
					base = beads.ParseJSONL(src)
				} else if !os.IsNotExist(err) {
					fmt.Fprintf(os.Stderr, "nugit plan normalize: %v\n", err)
					return 1
				}
			}
			scope, line := exportScope(*dir, *merge, plans, committed, st)
			fmt.Println(line)
			nextBase = beads.NextBase(st, committed, base, scope)
			var rep beads.MergeReport
			st, rep = beads.Merge(st, committed, base, scope)
			how := "three-way against the last export"
			if rep.NoBase {
				how = "no base: by timestamp"
			}
			fmt.Printf("  merge   %s (%s): %d bead(s) took main's changes\n", *merge, how, rep.Taken())
			printIDs("not in the database", rep.Missing)
			printIDs("database behind "+*merge, rep.Committed)
			printIDs("merged field by field", rep.Merged)
			printIDs("CONFLICT, both changed a field — kept the database's value", rep.Conflicts)
			printIDs("deleted", rep.Deleted)
			printIDs("changed in the database outside the scope, written as "+*merge+" has them (-plans to include)", rep.Outside)
		}
	}
	// Normalizing collapses a duplicate id the way the reader does, last write
	// wins — which means it WRITES DOWN a step's disappearance that was until
	// now only a rendering quirk. Say so: a store this tool silently pruned is
	// the same failure the tool exists to surface.
	if len(st.DuplicateIDs) > 0 {
		fmt.Printf("  ! %d duplicate id(s) collapsed, last occurrence wins: %s\n",
			len(st.DuplicateIDs), strings.Join(st.DuplicateIDs, ", "))
		fmt.Println("    Check each one in `bd` first — normalizing makes the drop permanent.")
	}
	layout := beads.Monolith
	switch {
	case *split && (*perBead || st.PerBead()):
		layout = beads.PerBead
	case *split:
		layout = beads.PerPlan
	}
	out, err := beads.NormalizeLayout(st, layout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit plan normalize: %v\n", err)
		return 1
	}

	var dests []string
	for d := range out {
		dests = append(dests, d)
	}
	sort.Strings(dests)

	changed := 0
	for _, d := range dests {
		cur, _ := os.ReadFile(filepath.Join(*dir, d))
		n := bytes.Count(out[d], []byte("\n"))
		switch {
		case bytes.Equal(cur, out[d]):
			fmt.Printf("  ok      %s (%d steps, already canonical)\n", d, n)
		case cur == nil:
			changed++
			fmt.Printf("  create  %s (%d steps)\n", d, n)
		default:
			changed++
			fmt.Printf("  rewrite %s (%d steps)\n", d, n)
		}
	}
	// With -split the sources are consumed, not kept: leaving them behind would
	// double every step in the store, and nugit's reader would then dedup them
	// last-write-wins with no way to tell which copy is current.
	var stale []string
	if *split {
		for _, f := range st.Files {
			if _, kept := out[f]; !kept && st.Stats[f].Parsed > 0 {
				stale = append(stale, f)
				fmt.Printf("  remove  %s (its steps moved into %s)\n", f, map[bool]string{true: "per-bead files", false: "per-plan files"}[layout == beads.PerBead])
			}
		}
	}
	if !*write {
		fmt.Printf("\n%d file(s) would change. Re-run with -write to apply, then commit and re-export from `bd` as usual.\n", changed+len(stale))
		return 0
	}
	saveBase := *mergeBase != "" && *merge != ""
	for _, d := range dests {
		full := filepath.Join(*dir, d)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "nugit plan normalize: %v\n", err)
			return 1
		}
		if err := os.WriteFile(full, out[d], 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "nugit plan normalize: %v\n", err)
			return 1
		}
	}
	for _, f := range stale {
		if err := os.Remove(filepath.Join(*dir, f)); err != nil {
			fmt.Fprintf(os.Stderr, "nugit plan normalize: %v\n", err)
			return 1
		}
	}
	fmt.Printf("\nwrote %d file(s).\n", len(dests))
	// The next base goes last, once the shards are down: a run that fails
	// before this point leaves the old base, which still matches the database.
	if saveBase {
		if err := writeAtomic(*mergeBase, nextBase); err != nil {
			fmt.Fprintf(os.Stderr, "nugit plan normalize: saving the next merge base: %v\n", err)
			return 1
		}
		fmt.Printf("saved the next merge base to %s (%d bead(s))\n", *mergeBase, bytes.Count(nextBase, []byte("\n")))
	}
	return 0
}

// writeAtomic replaces path with b through a rename, so a reader (or a crash)
// sees the old file or the new one, never half of one.
func writeAtomic(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // a no-op once renamed
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), 0o644); err != nil { // CreateTemp makes it 0600
		return err
	}
	return os.Rename(f.Name(), path)
}

// cmdReview serves the candidate lane in a browser (`nugit review`).
//
// It is the only nugit command that listens on a socket, and the only one that
// writes the store from a click. Both are deliberate: approving is a loop, and
// a loop needs a surface. Everything else holds — the server binds loopback,
// is started by hand, mutates only files already in the store, and commits
// nothing.
func cmdReview(args []string) int {
	fs := flag.NewFlagSet("review", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	port := fs.Int("port", 0, "loopback port (0 = pick a free one)")
	noOpen := fs.Bool("no-open", false, "print the URL instead of opening a browser")
	_ = fs.Parse(args)

	srv, err := review.New(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit review: %v\n", err)
		return 1
	}
	ln, url, err := srv.Listen(*port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit review: %v\n", err)
		return 1
	}
	n, perr := srv.PendingCount()
	switch {
	case perr != nil:
		fmt.Printf("  the store did not load cleanly: %v\n", perr)
	case n == 0:
		fmt.Println("  nothing is waiting on a decision — the candidate lane is empty.")
	default:
		fmt.Printf("  %d record(s) waiting on a decision\n", n)
	}
	fmt.Printf("\n  %s\n\n  Ctrl-C when you are done. Nothing is committed; review the diff and commit it yourself.\n\n", url)
	if !*noOpen {
		openBrowser(url)
	}
	if err := http.Serve(ln, srv.Handler()); err != nil {
		fmt.Fprintf(os.Stderr, "nugit review: %v\n", err)
		return 1
	}
	return 0
}

// openBrowser is best-effort: a failure prints nothing, because the URL is
// already on stdout and a headless machine is a normal place to run this.
func openBrowser(url string) {
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		cmd = "open"
	case "windows":
		cmd, args = "rundll32", []string{"url.dll,FileProtocolHandler"}
	default:
		cmd = "xdg-open"
	}
	if path, err := exec.LookPath(cmd); err == nil {
		_ = exec.Command(path, append(args, url)...).Start()
	}
}

// cmdOverlap lists the open work that touches what this branch touches
// (ADR-0065): open pull requests, and recently pushed branches with none,
// that change the same files, C4 components or store keys. Read-only.
func cmdOverlap(args []string) int {
	fs := flag.NewFlagSet("overlap", flag.ExitOnError)
	dir := fs.String("C", ".", "repo directory")
	base := fs.String("base", "", "target branch (default: origin's HEAD, e.g. origin/main)")
	head := fs.String("head", "HEAD", "the change to compare")
	recent := fs.Int("recent", 14, "count a pushed branch with no open PR when pushed within this many days (0: PRs only)")
	remote := fs.String("remote", "origin", "the remote whose fetched branches are read")
	noGitHub := fs.Bool("no-github", false, "do not ask gh for open pull requests")
	pairs := fs.Bool("pairs", false, "also compare every two pieces of open work with each other")
	format := fs.String("format", "markdown", "markdown | json")
	_ = fs.Parse(args)
	if *format != "markdown" && *format != "json" {
		fmt.Fprintf(os.Stderr, "nugit overlap: unknown -format %q (want markdown or json)\n", *format)
		return 2
	}
	repo := gitutil.Repo{Dir: *dir}
	g, err := overlap.Gather(*dir, overlap.GatherOptions{
		Base: *base, Remote: *remote, Recent: time.Duration(*recent) * 24 * time.Hour,
		NoGitHub: *noGitHub, Exclude: []string{checkedOutHead(repo, *head)},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit overlap: %v\n", err)
		return 1
	}
	h := *head
	if repo.Resolve(h) == "" {
		fmt.Fprintf(os.Stderr, "nugit overlap: cannot resolve -head %q\n", h)
		return 1
	}
	if repo.Resolve(h) == repo.Resolve(g.Base) {
		h = "" // on the target itself there is no change of ours to compare
		if !*pairs {
			fmt.Fprintf(os.Stderr, "nugit overlap: %s is the target branch itself; pass -pairs to compare the open work with each other\n", *head)
			return 1
		}
	}
	m := modelAtRef(repo, *head)
	v, err := overlap.Compute(overlap.Input{
		Repo: repo, Prefix: repo.Prefix(), Base: g.Base, Head: h, Model: m, Others: g.Works, Pairs: *pairs,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "nugit overlap: %v\n", err)
		return 1
	}
	v.Source, v.Unread = g.Source, g.Unread
	if *format == "json" {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "nugit overlap: %v\n", err)
			return 1
		}
		fmt.Println(string(b))
		return 0
	}
	fmt.Print(render.OverlapMarkdown(v))
	return 0
}

// prOverlap reads the open work beside a pr-render range. In a pull-request
// workflow the target is GITHUB_BASE_REF and the PR's own branch is
// GITHUB_HEAD_REF; elsewhere -base is the target and the checked-out branch
// is the change. -base may be a commit (a caller that passes the merge base),
// so the target branch named by the environment wins when it resolves.
func prOverlap(dir, base, head string, m model.Model) (model.OverlapView, error) {
	repo := gitutil.Repo{Dir: dir}
	target := base
	if ref := os.Getenv("GITHUB_BASE_REF"); ref != "" && repo.Resolve("origin/"+ref) != "" {
		target = "origin/" + ref
	}
	g, err := overlap.Gather(dir, overlap.GatherOptions{
		Base: target, Recent: overlap.DefaultRecent,
		Exclude: []string{checkedOutHead(repo, head), os.Getenv("GITHUB_HEAD_REF")},
	})
	if err != nil {
		return model.OverlapView{}, err
	}
	v, err := overlap.Compute(overlap.Input{
		Repo: repo, Prefix: repo.Prefix(), Base: g.Base, Head: head, Model: m, Others: g.Works,
	})
	if err != nil {
		return model.OverlapView{}, err
	}
	v.Source, v.Unread = g.Source, g.Unread
	return v, nil
}

// checkedOutHead is the checked-out branch when head is that branch's
// commit, so the change under review is not listed as its own open work;
// "" when head names something else, which leaves the checked-out branch
// as open work like any other.
func checkedOutHead(repo gitutil.Repo, head string) string {
	if b := repo.CurrentBranch(); b != "" && repo.Resolve(head) == repo.Resolve("HEAD") {
		return b
	}
	return ""
}

// modelAtRef parses the C4 model committed at ref, from the DSL path that
// ref's config names. A missing or unreadable model is an empty one: files
// then share no components, and the overlap is files and store keys only.
func modelAtRef(repo gitutil.Repo, ref string) model.Model {
	prefix := repo.Prefix()
	dsl := ".nugit/architecture/workspace.dsl"
	if src, err := repo.ShowFile(ref, prefix+".nugit/config.yml"); err == nil && src != "" {
		if cfg, err := config.LoadBytes([]byte(src)); err == nil && cfg.C4.DSL != "" {
			dsl = cfg.C4.DSL
		}
	}
	src, err := repo.ShowFile(ref, prefix+dsl)
	if err != nil || src == "" {
		return model.Model{}
	}
	return c4.Parse(src)
}
