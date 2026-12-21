// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

const modulePathPrefix = "github.com/microsoft/terraform-provider-sreagent/"

// testEvent is one line of `go test -json` output (cmd/test2json).
type testEvent struct {
	Action  string  `json:"Action"`
	Package string  `json:"Package"`
	Test    string  `json:"Test"`
	Output  string  `json:"Output"`
	Elapsed float64 `json:"Elapsed"`
}

type accPackage struct {
	result  string
	elapsed float64
	pass    int
	fail    int
	skip    int
}

type accTestResult struct {
	pkg    string
	test   string
	reason string
}

// accReport aggregates top-level test results per package from a go test
// -json stream. Subtests are not counted.
type accReport struct {
	prefix   string
	packages map[string]*accPackage
	output   map[string][]string
	failed   []accTestResult
	skipped  []accTestResult
	ran      int
}

func newAccReport(prefix string) *accReport {
	return &accReport{prefix: prefix, packages: map[string]*accPackage{}, output: map[string][]string{}}
}

func (r *accReport) add(ev testEvent) {
	if ev.Package == "" {
		return
	}
	name := strings.TrimPrefix(ev.Package, modulePathPrefix)
	p, ok := r.packages[name]
	if !ok {
		p = &accPackage{}
		r.packages[name] = p
	}
	if ev.Test == "" {
		switch ev.Action {
		case "pass", "fail", "skip":
			p.result = ev.Action
			p.elapsed = ev.Elapsed
		}
		return
	}
	if strings.Contains(ev.Test, "/") {
		return
	}
	key := name + " " + ev.Test
	counted := strings.HasPrefix(ev.Test, r.prefix)
	switch ev.Action {
	case "output":
		r.output[key] = append(r.output[key], strings.TrimRight(ev.Output, "\r\n"))
		if n := len(r.output[key]); n > 20 {
			r.output[key] = r.output[key][n-20:]
		}
		return
	case "pass":
		p.pass++
		if counted {
			r.ran++
		}
	case "fail":
		p.fail++
		if counted {
			r.ran++
		}
		r.failed = append(r.failed, accTestResult{pkg: name, test: ev.Test})
	case "skip":
		p.skip++
		if counted {
			r.skipped = append(r.skipped, accTestResult{pkg: name, test: ev.Test, reason: skipReason(r.output[key])})
		}
	default:
		return
	}
	delete(r.output, key)
}

// skipReason returns the message of the last t.Skip call in a test's output.
func skipReason(lines []string) string {
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "---") || strings.HasPrefix(line, "===") {
			continue
		}
		if _, msg, ok := strings.Cut(line, ".go:"); ok {
			if _, rest, ok := strings.Cut(msg, ": "); ok {
				return rest
			}
		}
		return line
	}
	return ""
}

func (r *accReport) markdown() string {
	names := make([]string, 0, len(r.packages))
	for n := range r.packages {
		names = append(names, n)
	}
	sort.Strings(names)

	var b strings.Builder
	b.WriteString("### Acceptance tests\n\n")
	b.WriteString("| Package | Result | Pass | Fail | Skip | Time |\n")
	b.WriteString("| --- | --- | ---: | ---: | ---: | ---: |\n")
	var pass, fail, skip int
	for _, n := range names {
		p := r.packages[n]
		if p.pass+p.fail+p.skip == 0 && p.result != "fail" && p.result != "" {
			continue
		}
		result := p.result
		if result == "" {
			result = "incomplete"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %d | %d | %d | %s |\n", n, result, p.pass, p.fail, p.skip, formatSeconds(p.elapsed))
		pass += p.pass
		fail += p.fail
		skip += p.skip
	}
	fmt.Fprintf(&b, "| **Total** | | %d | %d | %d | |\n\n", pass, fail, skip)
	fmt.Fprintf(&b, "%d `%s*` test(s) ran, %d failed, %d skipped.\n", r.ran, r.prefix, len(r.failed), len(r.skipped))
	writeList := func(title string, items []accTestResult) {
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n#### %s\n\n", title)
		for _, it := range items {
			if it.reason != "" {
				fmt.Fprintf(&b, "- `%s` %s: %s\n", it.pkg, it.test, it.reason)
			} else {
				fmt.Fprintf(&b, "- `%s` %s\n", it.pkg, it.test)
			}
		}
	}
	writeList("Failed", r.failed)
	writeList("Skipped", r.skipped)
	return b.String()
}

func formatSeconds(s float64) string {
	return time.Duration(s * float64(time.Second)).Round(100 * time.Millisecond).String()
}

// err reports failed tests, failed or unfinished packages, or a run in which
// no test with the prefix executed.
func (r *accReport) err() error {
	var bad []string
	for n, p := range r.packages {
		if p.result == "fail" || p.result == "" {
			bad = append(bad, n)
		}
	}
	sort.Strings(bad)
	switch {
	case len(r.failed) > 0 || len(bad) > 0:
		return fmt.Errorf("%d test(s) failed; failed or unfinished packages: %s", len(r.failed), strings.Join(bad, ", "))
	case r.ran == 0:
		return fmt.Errorf("no %s* test ran; every one was skipped or filtered out", r.prefix)
	}
	return nil
}

func runAccSummaryCmd(args []string) error {
	fs := flag.NewFlagSet("acc-summary", flag.ContinueOnError)
	in := fs.String("in", "", "Read go test -json output from this file instead of stdin")
	summary := fs.String("summary", os.Getenv("GITHUB_STEP_SUMMARY"), "Append the Markdown summary to this file (default $GITHUB_STEP_SUMMARY; stdout when empty)")
	prefix := fs.String("prefix", "TestAcc", "Test name prefix; the command fails unless at least one such test ran")
	if err := fs.Parse(args); err != nil {
		return err
	}

	var src io.Reader = os.Stdin
	if *in != "" {
		f, err := os.Open(*in)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		src = f
	}

	report, err := summarizeTestJSON(src, os.Stdout, *prefix)
	if err != nil {
		return err
	}
	md := report.markdown()
	if *summary == "" {
		fmt.Print("\n" + md)
	} else {
		f, err := os.OpenFile(*summary, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, werr := f.WriteString(md)
		if err := errors.Join(werr, f.Close()); err != nil {
			return err
		}
	}
	return report.err()
}

// summarizeTestJSON reads a go test -json stream, echoes the plain test output
// to echo so the job log stays readable, and returns the aggregated report.
// Lines that are not JSON events, such as build errors, are echoed unchanged.
func summarizeTestJSON(src io.Reader, echo io.Writer, prefix string) (*accReport, error) {
	report := newAccReport(prefix)
	sc := bufio.NewScanner(src)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		var ev testEvent
		if len(line) == 0 || line[0] != '{' || json.Unmarshal(line, &ev) != nil {
			_, _ = fmt.Fprintf(echo, "%s\n", line)
			continue
		}
		if ev.Action == "output" || ev.Action == "build-output" {
			_, _ = io.WriteString(echo, ev.Output)
		}
		report.add(ev)
	}
	return report, sc.Err()
}
