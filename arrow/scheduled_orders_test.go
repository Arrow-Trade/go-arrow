package arrow

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

func TestPlaceScheduledOrder(t *testing.T) {
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/order/scheduled" {
			t.Fatalf("got %s %s, want POST /order/scheduled", r.Method, r.URL.Path)
		}
		body, _ := readBody(r)
		var req map[string]any
		if err := json.Unmarshal(body, &req); err != nil {
			t.Fatal(err)
		}
		if req["executionTime"] != "13:47" || req["order"] != "MKT" {
			t.Fatalf("body = %v", req)
		}
		if _, ok := req["triggerPrice"]; ok {
			t.Fatalf("triggerPrice sent when empty: %v", req)
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"orderNo":"SCH1","triggerAt":"2026-11-30T13:47:00","message":"order created successfully"}}`))
	})
	defer server.Close()

	placed, err := client.PlaceScheduledOrder(ScheduledOrderRequest{
		Exchange: "NSE", Symbol: "IDEA-EQ", Quantity: "1", Product: string(ProductCNC),
		TransactionType: string(TransactionTypeBuy), OrderType: string(OrderTypeMarket),
		Price: "0", Validity: string(ValidityDAY), ExecutionTime: "13:47",
	})
	if err != nil {
		t.Fatal(err)
	}
	if placed.OrderNo != "SCH1" || placed.TriggerAt != "2026-11-30T13:47:00" {
		t.Fatalf("placed = %+v", placed)
	}
}

func TestGetScheduledOrders(t *testing.T) {
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/order/scheduled" {
			t.Fatalf("got %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"status":"success","data":[{"id":"SCH1","orderStatus":"executed","orderID":"26113000000001"}]}`))
	})
	defer server.Close()

	orders, err := client.GetScheduledOrders()
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 1 || orders[0].OrderStatus != "executed" || orders[0].OrderID != "26113000000001" {
		t.Fatalf("orders = %+v", orders)
	}
}

func TestModifyScheduledOrder(t *testing.T) {
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/order/scheduled/SCH1" {
			t.Fatalf("got %s %s", r.Method, r.URL.Path)
		}
		body, _ := readBody(r)
		var req map[string]any
		_ = json.Unmarshal(body, &req)
		if req["executionTime"] != "14:00" || req["quantity"] != "2" {
			t.Fatalf("body = %v", req)
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"message":"order modified successfully"}}`))
	})
	defer server.Close()

	msg, err := client.ModifyScheduledOrder("SCH1", ScheduledOrderModifyRequest{
		Quantity: "2", Product: string(ProductCNC), OrderType: string(OrderTypeLimit),
		Price: "7.50", Validity: string(ValidityDAY), ExecutionTime: "14:00",
	})
	if err != nil || msg != "order modified successfully" {
		t.Fatalf("msg = %q, err = %v", msg, err)
	}
}

func TestCancelScheduledOrder(t *testing.T) {
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/order/scheduled/SCH1" {
			t.Fatalf("got %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"message":"order cancelled successfully"}}`))
	})
	defer server.Close()

	if err := client.CancelScheduledOrder("SCH1"); err != nil {
		t.Fatal(err)
	}
}

func TestCancelScheduledOrdersSendsIDsBody(t *testing.T) {
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/order/scheduled" {
			t.Fatalf("got %s %s", r.Method, r.URL.Path)
		}
		body, _ := readBody(r)
		if string(body) != `{"ids":["SCH1","SCH2"]}` {
			t.Fatalf("body = %s", body)
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"statuses":{"SCH1":"order cancelled successfully","SCH2":"order already in terminal status"},"message":"orders cancelled successfully"}}`))
	})
	defer server.Close()

	statuses, err := client.CancelScheduledOrders([]string{"SCH1", "SCH2"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"SCH1": "order cancelled successfully", "SCH2": "order already in terminal status"}
	if !reflect.DeepEqual(statuses, want) {
		t.Fatalf("statuses = %v", statuses)
	}
}

func TestScheduledOrderFailureStatus(t *testing.T) {
	client, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"failure","message":"order not found"}`))
	})
	defer server.Close()

	if err := client.CancelScheduledOrder("NOPE"); err == nil {
		t.Fatal("want error for failure status")
	}
}

func TestOptionChainRequestOmitsDepthAndGreeksByDefault(t *testing.T) {
	plain, _ := json.Marshal(OptionChainRequest{Underlying: "NIFTY", Exchange: ExchangeINDEX, Count: "10", Expiry: "21-JUL-2026"})
	var m map[string]any
	_ = json.Unmarshal(plain, &m)
	if _, ok := m["depth"]; ok {
		t.Fatalf("depth sent by default: %s", plain)
	}
	if _, ok := m["greeks"]; ok {
		t.Fatalf("greeks sent by default: %s", plain)
	}
	full, _ := json.Marshal(OptionChainRequest{Underlying: "NIFTY", Exchange: ExchangeINDEX, Count: "10", Expiry: "21-JUL-2026", Depth: "1", Greeks: true})
	_ = json.Unmarshal(full, &m)
	if m["depth"] != "1" || m["greeks"] != true {
		t.Fatalf("full = %s", full)
	}
}
