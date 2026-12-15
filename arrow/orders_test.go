package arrow

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPlaceOrderMCXFO(t *testing.T) {
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/order/regular" {
			t.Fatalf("path = %s, want /order/regular", r.URL.Path)
		}
		body, err := readBody(r)
		if err != nil {
			t.Fatal(err)
		}
		var req map[string]any
		if err := json.Unmarshal(body, &req); err != nil {
			t.Fatal(err)
		}
		if req["exchange"] != "MCXFO" {
			t.Fatalf("exchange = %v, want MCXFO", req["exchange"])
		}
		if req["symbol"] != "GOLDPETAL31JUL26F" {
			t.Fatalf("symbol = %v, want GOLDPETAL31JUL26F", req["symbol"])
		}
		if req["product"] != "I" {
			t.Fatalf("product = %v, want I", req["product"])
		}
		if req["order"] != "LMT" {
			t.Fatalf("order = %v, want LMT", req["order"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","data":{"orderNo":"26072701000257","requestTime":"2026-07-27T10:00:00Z"}}`))
	})
	defer server.Close()

	resp, err := client.PlaceOrder("regular", OrderRequest{
		Exchange:        string(ExchangeMCXFO),
		Quantity:        "1",
		DisclosedQty:    "0",
		Product:         string(ProductMIS),
		Symbol:          "GOLDPETAL31JUL26F",
		TransactionType: string(TransactionTypeBuy),
		OrderType:       string(OrderTypeLimit),
		Price:           "14300.0",
		Validity:        string(ValidityDAY),
		TriggerPrice:    "0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Data.OrderNo != "26072701000257" {
		t.Fatalf("orderNo = %q, want 26072701000257", resp.Data.OrderNo)
	}
}

func TestModifyOrderMCXFO(t *testing.T) {
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Fatalf("method = %s, want PATCH", r.Method)
		}
		if r.URL.Path != "/order/regular/26072701000257" {
			t.Fatalf("path = %s, want /order/regular/26072701000257", r.URL.Path)
		}
		body, err := readBody(r)
		if err != nil {
			t.Fatal(err)
		}
		var req map[string]any
		if err := json.Unmarshal(body, &req); err != nil {
			t.Fatal(err)
		}
		if req["exchange"] != "MCXFO" {
			t.Fatalf("exchange = %v, want MCXFO", req["exchange"])
		}
		if req["price"] != "14320.0" {
			t.Fatalf("price = %v, want 14320.0", req["price"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","message":"Order modified"}`))
	})
	defer server.Close()

	_, err := client.ModifyOrder("regular", "26072701000257", OrderRequest{
		Exchange:        string(ExchangeMCXFO),
		Quantity:        "1",
		DisclosedQty:    "0",
		Product:         string(ProductMIS),
		Symbol:          "GOLDPETAL31JUL26F",
		TransactionType: string(TransactionTypeBuy),
		OrderType:       string(OrderTypeLimit),
		Price:           "14320.0",
		Validity:        string(ValidityDAY),
		TriggerPrice:    "0",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCancelOrderMCXFO(t *testing.T) {
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Fatalf("method = %s, want DELETE", r.Method)
		}
		if r.URL.Path != "/order/regular/26072701000257" {
			t.Fatalf("path = %s, want /order/regular/26072701000257", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","data":{"message":"Order cancelled"}}`))
	})
	defer server.Close()

	if err := client.CancelOrder("regular", "26072701000257"); err != nil {
		t.Fatal(err)
	}
}

func TestCancelAllOrdersCancelsStandingOnly(t *testing.T) {
	var cancelled []string
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/orders":
			_, _ = w.Write([]byte(`{"status":"success","data":[
				{"id":"open-1","orderStatus":"OPEN"},
				{"id":"done-1","orderStatus":"COMPLETE"},
				{"id":"pending-1","orderStatus":"TRIGGER_PENDING"},
				{"id":"new-1","orderStatus":"PENDING"}
			]}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/order/regular/open-1":
			cancelled = append(cancelled, "open-1")
			_, _ = w.Write([]byte(`{"status":"success","data":{"message":"cancelled"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/order/regular/pending-1":
			cancelled = append(cancelled, "pending-1")
			_, _ = w.Write([]byte(`{"status":"success","data":{"message":"cancelled"}}`))
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
	defer server.Close()

	err := client.CancelAllOrders()
	if err == nil {
		t.Fatal("expected error when a PENDING order remains (exchange binary down)")
	}
	if !strings.Contains(err.Error(), "PENDING") {
		t.Fatalf("error = %v, want PENDING", err)
	}
	if len(cancelled) != 2 {
		t.Fatalf("cancelled = %v, want open-1 and pending-1", cancelled)
	}
}

func TestPlaceBasketOrder(t *testing.T) {
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/order/regular/basket" {
			t.Fatalf("got %s %s, want POST /order/regular/basket", r.Method, r.URL.Path)
		}
		body, err := readBody(r)
		if err != nil {
			t.Fatal(err)
		}
		var legs []map[string]any
		if err := json.Unmarshal(body, &legs); err != nil {
			t.Fatal(err)
		}
		if len(legs) != 2 || legs[0]["symbol"] != "IDEA-EQ" || legs[1]["symbol"] != "AXISBANK-EQ" || legs[1]["price"] != "1400" {
			t.Fatalf("legs = %v", legs)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","data":{"requestTime":"2026-12-15T10:00:00+05:30","orderNo":["26121501000101","26121501000102"]}}`))
	})
	defer server.Close()

	leg := func(symbol, price, qty string) OrderRequest {
		return OrderRequest{Exchange: "NSE", Symbol: symbol, Quantity: qty, DisclosedQty: "0", Product: "I",
			TransactionType: "B", OrderType: "LMT", Price: price, Validity: "DAY"}
	}
	resp, err := client.PlaceBasketOrder([]OrderRequest{leg("IDEA-EQ", "8", "2"), leg("AXISBANK-EQ", "1400", "1")})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.OrderNo) != 2 || resp.OrderNo[1] != "26121501000102" {
		t.Fatalf("orderNo = %v", resp.OrderNo)
	}
}

func TestPlaceBasketOrderRejectsBadSizeAndInvalidLeg(t *testing.T) {
	if _, err := (&Client{}).PlaceBasketOrder(nil); err == nil {
		t.Fatal("empty basket: want error")
	}
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"status":"failure","message":"invalid trading symbol at index 1","errorCode":400}`))
	})
	defer server.Close()
	_, err := client.PlaceBasketOrder([]OrderRequest{{Symbol: "IDEA-EQ"}, {Symbol: "NOPE"}})
	if err == nil || !strings.Contains(err.Error(), "invalid trading symbol at index 1") {
		t.Fatalf("err = %v, want the server message", err)
	}
}
