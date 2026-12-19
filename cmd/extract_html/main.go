// Command extract-html extracts JSON from HTML on stdin, at a URL, or in a directory.
//
// Extract data using a mapping file:
//
//	extract-html -mappings mappings.json < page.html
//	extract-html -url https://example.com/page -mappings mappings.json
//	extract-html -dir ./pages -mappings mappings.json
//
// Inspect matching elements or find selectors:
//
//	extract-html -selector "div#firmInfo" < page.html
//	extract-html -selector "#kontakty-firmy" -text < page.html
//	extract-html -find-text "Contact" < page.html
//	extract-html -find-range 10:25 < page.html
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"extract_html/internal/extracthtml"
)

var version = "v0.0.1"

const (
	exitFailure = 1
	exitUsage   = 2
)

// main runs extract-html with the process arguments and exits with its status code.
func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr, http.DefaultClient))
}

// options holds the flags for one invocation of extract-html.
type options struct {
	url               string
	timeout           time.Duration
	dir               string
	mappingsPath      string
	printCategoryURLs bool
	selector          string
	onlyText          bool

	// A nil pointer means the flag was omitted. An explicit empty value is invalid.
	findRange *string
	findText  *string
}

// parseFlags parses command-line flags and writes usage and diagnostics to stderr.
func parseFlags(args []string, stderr io.Writer) (options, error) {
	// Keep flag parsing local so repeated calls to run start with fresh defaults.
	fs := flag.NewFlagSet("extract-html", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var opts options

	// Read from stdin by default. The timeout applies only to HTTP requests.
	fs.StringVar(&opts.url, "url", "", "Optional: fetch HTML from URL instead of stdin")
	fs.DurationVar(&opts.timeout, "timeout", 20*time.Second, "Timeout for -url fetch")
	fs.StringVar(&opts.dir, "dir", "", "Optional: directory containing HTML files to parse (one record per file)")

	// Pagination uses the mappings to extract the total number of results.
	fs.StringVar(&opts.mappingsPath, "mappings", "", "Path to mappings JSON file (required for JSON extraction)")
	fs.BoolVar(&opts.printCategoryURLs, "printCategoryUrls", false,
		"Print paginated category URLs inferred from extracted count (25 per page). Requires -url.")

	// Use -selector to inspect known matches or a search flag to discover selectors.
	fs.StringVar(&opts.selector, "selector", "", "Debug: CSS selector to print matches for (not JSON)")
	fs.BoolVar(&opts.onlyText, "text", false, "Debug: print text blocks for -selector matches (not JSON)")
	findRange := fs.String("find-range", "", "Find CSS selectors for numeric text in inclusive MIN:MAX (URL or stdin)")
	findText := fs.String("find-text", "", "Find CSS selectors by literal text snippet (case-insensitive, URL or stdin)")

	if err := fs.Parse(args); err != nil {
		return options{}, err
	}

	// Visit reports only flags the caller supplied. This lets us reject
	// an empty value such as -find-text= even though the default is also empty.
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "find-range":
			opts.findRange = findRange
		case "find-text":
			opts.findText = findText
		}
	})
	return opts, nil
}

// run returns 0 on success, 1 on operational failure, or 2 for invalid usage or configuration.
func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, client *http.Client) int {
	// Handle version first so trailing arguments cannot trigger flag errors.
	if len(args) > 0 && args[0] == "version" {
		fmt.Fprintln(stdout, version)
		return 0
	}

	opts, err := parseFlags(args, stderr)
	if err != nil {
		// The flag package has already written the diagnostic.
		return exitUsage
	}

	cmd := command{stdin: stdin, stdout: stdout, stderr: stderr, client: client}

	// Inspection works on a single page and needs no mapping file.
	if opts.findRange != nil || opts.findText != nil || opts.selector != "" {
		return cmd.inspect(ctx, opts)
	}
	return cmd.extract(ctx, opts)
}

// command holds the streams and HTTP client used by one invocation.
type command struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	client *http.Client
}

// validateSearch returns the numeric bounds for range searches.
// Text searches and selector debugging leave both bounds at zero.
func (opts options) validateSearch() (float64, float64, error) {
	// Selector debugging has no search term to validate.
	if opts.findRange == nil && opts.findText == nil {
		return 0, 0, nil
	}

	// Check for conflicting modes first so the caller knows which flags to remove.
	if (opts.findRange != nil && opts.findText != nil) || opts.selector != "" ||
		opts.mappingsPath != "" || opts.dir != "" || opts.printCategoryURLs || opts.onlyText {
		return 0, 0, errors.New("use one of -find-range or -find-text with -url or stdin and optional -timeout")
	}
	if opts.findRange != nil {
		return parseRange(*opts.findRange)
	}

	// Trim only for validation. Spaces around a literal snippet can affect matches.
	if strings.TrimSpace(*opts.findText) == "" {
		return 0, 0, errors.New("-find-text requires a nonempty snippet")
	}
	return 0, 0, nil
}

// inspect prints matching elements or writes search results as JSON.
func (c command) inspect(ctx context.Context, opts options) int {
	// Reject invalid searches before waiting for stdin or making an HTTP request.
	lo, hi, err := opts.validateSearch()
	if err != nil {
		fmt.Fprintln(c.stderr, err)
		return exitUsage
	}

	loader := extracthtml.NewLoader(c.client, opts.timeout)
	html, err := loader.Load(ctx, extracthtml.Input{URL: opts.url, Stdin: c.stdin})
	if err != nil {
		fmt.Fprintf(c.stderr, "load html: %v\n", err)
		return exitFailure
	}

	// Print each match as outer HTML or plain text and skip JSON encoding.
	if opts.selector != "" {
		if err := extracthtml.DebugPrintSelector(c.stdout, html, opts.selector, opts.onlyText); err != nil {
			fmt.Fprintf(c.stderr, "debug selector: %v\n", err)
			return exitFailure
		}
		return 0
	}

	// Both searches produce JSON. Only the matching rule differs.
	var hits any
	if opts.findText != nil {
		hits, err = extracthtml.FindText(html, *opts.findText)
	} else {
		hits, err = extracthtml.FindRange(html, lo, hi)
	}
	if err == nil {
		err = c.encoder().Encode(hits)
	}
	if err != nil {
		fmt.Fprintf(c.stderr, "find selectors: %v\n", err)
		return exitFailure
	}
	return 0
}

// parseRange parses MIN:MAX as finite, inclusive bounds with MIN <= MAX.
func parseRange(s string) (float64, float64, error) {
	left, right, ok := strings.Cut(s, ":")
	lo, errLo := extracthtml.ParseRangeNumber(left)
	hi, errHi := extracthtml.ParseRangeNumber(right)

	// An order check alone would admit NaN and infinite bounds.
	// Equal bounds are valid because the range includes both endpoints.
	if !ok || errLo != nil || errHi != nil || !finite(lo) || !finite(hi) || lo > hi {
		return 0, 0, errors.New("expected -find-range MIN:MAX with finite MIN <= MAX")
	}
	return lo, hi, nil
}

// finite reports whether n is neither infinite nor NaN.
func finite(n float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0)
}

// extract applies the mappings to the selected input and writes JSON or pagination URLs.
func (c command) extract(ctx context.Context, opts options) int {
	// Check the mappings before reading any HTML. A missing or unreadable
	// mapping file is a configuration error in every extraction mode.
	if opts.mappingsPath == "" {
		fmt.Fprintln(c.stderr, "missing -mappings")
		return exitUsage
	}
	mf, err := extracthtml.LoadMappingFile(opts.mappingsPath)
	if err != nil {
		fmt.Fprintf(c.stderr, "load mappings: %v\n", err)
		return exitUsage
	}

	// Pagination takes precedence over directory extraction and requires a URL.
	input := extracthtml.Input{URL: opts.url, Stdin: c.stdin}
	if opts.printCategoryURLs {
		if opts.url == "" {
			fmt.Fprintln(c.stderr, "-printCategoryUrls requires -url")
			return exitUsage
		}
		input.Stdin = nil
	} else if opts.dir != "" {
		// Stream one JSON array so the command can process files as it reads them.
		if err := extracthtml.StreamFromDir(c.stdout, opts.dir, mf, c.encoder()); err != nil {
			fmt.Fprintf(c.stderr, "dir extract: %v\n", err)
			return exitFailure
		}
		return 0
	}

	// The remaining modes need a single page from the URL or stdin.
	loader := extracthtml.NewLoader(c.client, opts.timeout)
	html, err := loader.Load(ctx, input)
	if err != nil {
		fmt.Fprintf(c.stderr, "load html: %v\n", err)
		return exitFailure
	}

	// Use the extracted count to print page URLs directly to stdout.
	if opts.printCategoryURLs {
		if err := extracthtml.PrintPagingURLs(c.stdout, opts.url, html, mf); err != nil {
			fmt.Fprintf(c.stderr, "printCategoryUrls: %v\n", err)
			return exitFailure
		}
		return 0
	}

	// A record selector scopes the mappings to each matching container.
	// Without one, the mappings apply once to the whole page.
	var result any
	if mf.RecordSelector != "" {
		result, err = extracthtml.ExtractRecordsHTML(html, mf.RecordSelector, mf.Mappings)
		if err != nil {
			fmt.Fprintf(c.stderr, "extract records: %v\n", err)
			return exitFailure
		}
	} else {
		result, err = extracthtml.ExtractOneHTML(html, mf.Mappings)
		if err != nil {
			fmt.Fprintf(c.stderr, "extract: %v\n", err)
			return exitFailure
		}
	}

	// Write the complete result as one JSON value, either an array or an object.
	if err := c.encoder().Encode(result); err != nil {
		fmt.Fprintf(c.stderr, "encode json: %v\n", err)
		return exitFailure
	}
	return 0
}

// encoder returns a JSON encoder that writes to stdout without escaping HTML characters.
func (c command) encoder() *json.Encoder {
	enc := json.NewEncoder(c.stdout)
	// Keep characters such as <, >, and & readable in standalone JSON output.
	enc.SetEscapeHTML(false)
	return enc
}
