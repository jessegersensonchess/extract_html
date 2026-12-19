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

func TestFindTextURL(t *testing.T) {
	const page = `<div><p id="a">Today: In&nbsp;<b>Stock</b> [A+]</p>
		<p><span id="b">IN STOCK [A+] now</span></p>
		<script>in stock [a+]</script><p>in stock A</p></div>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(page))
	}))
	defer server.Close()
	var out, diag bytes.Buffer
	args := []string{"-url", server.URL, "-find-text", " in  stock [a+] "}
	code := run(context.Background(), args, nil, &out, &diag, server.Client())
	var hits []extracthtml.TextHit
	if code != 0 || json.Unmarshal(out.Bytes(), &hits) != nil || len(hits) != 2 {
		t.Fatalf("code=%d output=%s errors=%s", code, out.String(), diag.String())
	}
	if hits[0].Selector != "#a" || hits[0].Text != "Today: In\u00a0Stock [A+]" ||
		hits[1].Selector != "#b" || hits[1].Text != "IN STOCK [A+] now" {
		t.Fatal(hits)
	}
}

func TestFindTextStdin(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"-find-text", "missing"}, 0, "[]"},
		{[]string{"-find-text", "čaj"}, 0, `[{"selector":"#tea","text":"Čaj & káva"}]`},
		{[]string{"-find-text", " "}, 2, ""},
		{[]string{"-find-text", "tea", "-find-range", "50:100"}, 2, ""},
	} {
		var out, diag bytes.Buffer
		input := strings.NewReader(`<div><em id="tea">Čaj &amp; káva</em></div>`)
		code := run(context.Background(), tc.args, input, &out, &diag, http.DefaultClient)
		if code != tc.code || strings.TrimSpace(out.String()) != tc.want {
			t.Fatalf("%v: code=%d output=%s errors=%s", tc.args, code, out.String(), diag.String())
		}
	}
}
