# Find candidate selectors by numeric range

From the module directory with Go 1.25 or later:

    go test ./cmd/extract_html ./internal/extracthtml
    go build -o extract-html ./cmd/extract_html
    ./extract-html -url 'https://example.com/product' -find-range '50.00:100.00'
    printf '%s' '<span id="price">EUR 72.50</span>' | ./extract-html -find-range 50:100

The stdin example should print:

    [{"selector":"#price","value":72.5,"raw":"72.50","text":"EUR 72.50"}]

Each hit represents one number within the inclusive bounds. A selector may repeat
if there are several numbers in the same element. Use text to check context.
For the example above, a single-object mapping that extracts the numeric string is:

    {"mappings":[{"selector":"#price","extract":"text","match":"([0-9]+[.][0-9]+)","json_path":"price"}]}

Selectors are document-relative and verified against the fetched snapshot.
Positional selectors may break after reordering. Verify the intended field across
pages before adopting a rule. No mappings are changed. No matches gives [] and
exit 0. Invalid bounds give exit 2. Fetch or discovery errors give exit 1.

The scanner reads individual body text nodes, including CSS-hidden text, skipping
script, style, template, noscript and textarea. It does not render JavaScript,
inspect attributes, or join numbers split across tags. It accepts integers and
signed decimals with dot or comma and optional exponent. Values and bounds also accept comma
groups of three digits followed by a decimal point and fraction. For example:

    printf '%s' '<span id="price">$3,683.00</span>' | ./extract-html -find-range '3,600.00:3,700.00'

    [{"selector":"#price","value":3683,"raw":"3,683.00","text":"$3,683.00"}]

A single comma without a decimal point remains a decimal separator (3,683
means 3.683). Use 3683 or 3,683.00 for three thousand six hundred eighty-three.
Dates, IDs and unrelated
values can give false positives. Selector checks rescan the document and can be
slow on large result sets. Use as an on-demand diagnostic.

## Find selectors from a text snippet

    ./extract-html -url 'https://example.com/product' -find-text 'in stock'
    printf '%s' '<p id="availability">Currently <b>In</b> stock</p>' | ./extract-html -find-text 'in stock'

Expected stdin output:

    [{"selector":"#availability","text":"Currently In stock"}]

The snippet is a literal substring. Both sides are lowercased and whitespace
runs (including nonbreaking spaces) collapse to a single space. Inline tags
do not insert spaces. A br tag counts as a space during matching. The text
field shows the original trimmed extraction, so spacing can differ. The scanner
ignores the same element types as numeric discovery. It does not render CSS or
JavaScript. It returns each innermost matching element once, omitting any
ancestor with a matching descendant. No match yields []. Choose one discovery
mode per run. Empty snippets and conflicting modes give exit code 2.
