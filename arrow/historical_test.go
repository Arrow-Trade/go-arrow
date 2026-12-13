package arrow

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestGetHistoricalData(t *testing.T) {
	var got map[string]any
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/" || r.Header.Get("token") != "test-token" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		body, _ := readBody(r)
		_ = json.Unmarshal(body, &got)
		w.Write([]byte(`[["2026-12-10T00:00:00+0530",27500,38340,23230,24200,9973015,8538665]]`))
	})
	defer server.Close()
	historicalBaseURL = server.URL
	defer func() { historicalBaseURL = "https://historical-api.arrow.trade" }()

	raw, err := client.GetHistoricalData(HistoricalRequest{
		ExchangeSegment: "NSEFO", Interval: "day", From: "2026-12-09T00:00:00", To: "2026-12-10T23:59:59",
		Underlying: "NIFTY", Expiry: "29-Dec-2026", OptionType: "CE", Strike: 2600000, OI: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]any
	if err := json.Unmarshal(raw, &rows); err != nil || len(rows) != 1 || len(rows[0]) != 7 {
		t.Fatalf("rows = %v, err = %v", rows, err)
	}
	if got["strike"] != float64(2600000) || got["oi"] != true || got["optionType"] != "CE" {
		t.Errorf("body = %v", got)
	}
	if _, ok := got["symbol"]; ok {
		t.Errorf("empty symbol should be omitted: %v", got)
	}
}

func TestGetHistoricalDataError(t *testing.T) {
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"errorMessage":"too much data requested","status":"error","errorCode":"BadRequestError"}`))
	})
	defer server.Close()
	historicalBaseURL = server.URL
	defer func() { historicalBaseURL = "https://historical-api.arrow.trade" }()

	if _, err := client.GetHistoricalData(HistoricalRequest{ExchangeSegment: "NSECM", Symbol: "SBIN"}); err == nil {
		t.Fatal("expected an error for HTTP 400")
	}
}

func TestGetHistoricalContracts(t *testing.T) {
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/contracts" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.Write([]byte(`{"NIFTY":{"2026-12-29":{"CE":[2600000],"PE":[2600000],"FUT":true}}}`))
	})
	defer server.Close()
	historicalBaseURL = server.URL
	defer func() { historicalBaseURL = "https://historical-api.arrow.trade" }()

	out, err := client.GetHistoricalContracts(HistoricalContractsRequest{
		ExchangeSegment: "NSEFO", From: "2026-12-01T00:00:00", To: "2026-12-11T23:59:59", Underlying: "NIFTY",
	})
	if err != nil {
		t.Fatal(err)
	}
	e := out["NIFTY"]["2026-12-29"]
	if !e.FUT || len(e.CE) != 1 || e.CE[0] != 2600000 {
		t.Errorf("contracts = %+v", out)
	}
}
