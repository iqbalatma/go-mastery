package main

import "testing"

func TestParseTestJSON(t *testing.T) {
	in := `{"Action":"run","Test":"TestA"}
{"Action":"output","Test":"TestA","Output":"--- FAIL: TestA\n"}
{"Action":"run","Test":"TestA/sub"}
{"Action":"pass","Test":"TestA/sub"}
{"Action":"fail","Test":"TestA"}
{"Action":"run","Test":"TestB"}
{"Action":"pass","Test":"TestB"}
{"Action":"output","Output":"FAIL\n"}
{"Action":"output","Output":"WARNING: DATA RACE\n"}
`
	run := parseTestJSON([]byte(in))
	if len(run.Tests) != 2 || run.Tests[0].Passed || !run.Tests[1].Passed {
		t.Fatalf("got %+v", run.Tests)
	}
	if run.Tests[0].Output != "--- FAIL: TestA\n" || run.Raw != "WARNING: DATA RACE" {
		t.Fatalf("output=%q raw=%q", run.Tests[0].Output, run.Raw)
	}
}
