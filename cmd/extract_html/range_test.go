package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"extract_html/internal/extracthtml"
)

func TestRangeURL(t *testing.T) {
	const page = `<div><span id="price">EUR 72.50</span><span>50.00</span><span>100,00%</span></div>
		<script>66</script><style>70</style><p>49.99 100.01 -75 155.50</p>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(page))
	}))
	defer server.Close()
	var out, diag bytes.Buffer
	args := []string{"-url", server.URL, "-find-range", "50.00:100.00"}
	if code := run(context.Background(), args, nil, &out, &diag, server.Client()); code != 0 {
		t.Fatal(code, diag.String())
	}
	var hits []extracthtml.RangeHit
	if err := json.Unmarshal(out.Bytes(), &hits); err != nil || len(hits) != 3 {
		t.Fatal(err, out.String())
	}
	if hits[0].Selector != "#price" {
		t.Fatal(hits)
	}
	for i, want := range []float64{72.5, 50, 100} {
		h := hits[i]
		obj, err := extracthtml.ExtractOneHTML(page, []extracthtml.Mapping{
			{Selector: h.Selector, Extract: "text", JSONPath: "result"},
		})
		if err != nil || h.Value != want || obj["result"] != h.Text || !strings.Contains(h.Text, h.Raw) {
			t.Fatal(h, obj, err)
		}
	}
}

func TestRangeStdin(t *testing.T) {
	for _, bounds := range []string{"50:100", "100:50", "NaN:100", "50:Inf", "", "abc"} {
		var out, diag bytes.Buffer
		code := run(context.Background(), []string{"-find-range", bounds},
			strings.NewReader("<b>150</b>"), &out, &diag, http.DefaultClient)
		if bounds == "50:100" {
			if code != 0 || strings.TrimSpace(out.String()) != "[]" {
				t.Fatal(code, out.String(), diag.String())
			}
		} else if code != 2 {
			t.Fatal(bounds, code)
		}
	}
}

func TestGroupedRange(t *testing.T) {
	const page = `<span id="price">$3,683.00</span><b>36,83.00</b><i>3,683</i>`
	for _, tc := range []struct {
		bounds string
		want   int
	}{
		{"3600:3700", 1},
		{"3,683.00:3,683.00", 1},
		{"683:684", 0},
		{"3.683:3.683", 1},
	} {
		var out, diag bytes.Buffer
		code := run(context.Background(), []string{"-find-range", tc.bounds},
			strings.NewReader(page), &out, &diag, http.DefaultClient)
		var hits []extracthtml.RangeHit
		if code != 0 || json.Unmarshal(out.Bytes(), &hits) != nil || len(hits) != tc.want {
			t.Fatalf("%s: code=%d stdout=%s stderr=%s", tc.bounds, code, out.String(), diag.String())
		}
		if tc.want == 1 && tc.bounds != "3.683:3.683" {
			h := hits[0]
			if h.Selector != "#price" || h.Raw != "3,683.00" || h.Value != 3683 || h.Text != "$3,683.00" {
				t.Fatalf("unexpected hit: %+v", h)
			}
		}
	}
}
