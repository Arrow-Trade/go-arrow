package arrow

import (
	"encoding/json"
	"fmt"
)

// ScheduledOrderRequest places an order that Arrow sends to the exchange at ExecutionTime.
// The fields match OrderRequest, plus ExecutionTime in IST "HH:MM".
type ScheduledOrderRequest struct {
	Exchange        string `json:"exchange"`
	Symbol          string `json:"symbol"`
	Quantity        string `json:"quantity"`
	DisclosedQty    string `json:"disclosedQty,omitempty"`
	Product         string `json:"product"`
	TransactionType string `json:"transactionType"`
	OrderType       string `json:"order"`
	Price           string `json:"price"`
	Validity        string `json:"validity"`
	TriggerPrice    string `json:"triggerPrice,omitempty"`
	Remarks         string `json:"remarks,omitempty"`
	ExecutionTime   string `json:"executionTime"`
}

// ScheduledOrderModifyRequest changes a pending scheduled order. Exchange, symbol and
// transaction type cannot change. Send the current ExecutionTime to keep it.
type ScheduledOrderModifyRequest struct {
	Quantity      string `json:"quantity"`
	Product       string `json:"product"`
	OrderType     string `json:"order"`
	Price         string `json:"price"`
	Validity      string `json:"validity"`
	TriggerPrice  string `json:"triggerPrice,omitempty"`
	ExecutionTime string `json:"executionTime"`
}

// ScheduledOrderPlaced is the result of PlaceScheduledOrder. OrderNo identifies the
// scheduled order, not an exchange order.
type ScheduledOrderPlaced struct {
	OrderNo   string `json:"orderNo"`
	TriggerAt string `json:"triggerAt"`
	Message   string `json:"message"`
}

// ScheduledOrder is one row of GetScheduledOrders. OrderStatus is pending, processing,
// executed, failed or cancelled; OrderID holds the exchange order number once executed.
type ScheduledOrder struct {
	ID              string `json:"id"`
	ExchangeSegment string `json:"exchangeSegment"`
	Symbol          string `json:"symbol"`
	Token           string `json:"token"`
	Quantity        string `json:"quantity"`
	Price           string `json:"price"`
	TriggerPrice    string `json:"triggerPrice"`
	Product         string `json:"product"`
	TransactionType string `json:"transactionType"`
	OrderType       string `json:"order"`
	Validity        string `json:"validity"`
	Tags            string `json:"tags"`
	OrderStatus     string `json:"orderStatus"`
	TriggerAt       string `json:"triggerAt"`
	CreatedAt       string `json:"createdAt"`
	OrderID         string `json:"orderID"`
	AccountID       string `json:"accountID"`
	UserID          string `json:"userID"`
}

// PlaceScheduledOrder schedules an order (POST /order/scheduled).
func (c *Client) PlaceScheduledOrder(order ScheduledOrderRequest) (*ScheduledOrderPlaced, error) {
	var placed ScheduledOrderPlaced
	if err := c.scheduledOrderCall("/order/scheduled", "POST", order, &placed); err != nil {
		return nil, fmt.Errorf("scheduled order placement failed: %w", err)
	}
	return &placed, nil
}

// GetScheduledOrders lists scheduled orders that trigger today or later (GET /order/scheduled).
func (c *Client) GetScheduledOrders() ([]ScheduledOrder, error) {
	orders := []ScheduledOrder{}
	if err := c.scheduledOrderCall("/order/scheduled", "GET", nil, &orders); err != nil {
		return nil, fmt.Errorf("scheduled orders retrieval failed: %w", err)
	}
	return orders, nil
}

// ModifyScheduledOrder changes a pending scheduled order (PATCH /order/scheduled/{orderNo}).
// It returns the API message.
func (c *Client) ModifyScheduledOrder(orderNo string, order ScheduledOrderModifyRequest) (string, error) {
	var result struct {
		Message string `json:"message"`
	}
	if err := c.scheduledOrderCall("/order/scheduled/"+orderNo, "PATCH", order, &result); err != nil {
		return "", fmt.Errorf("scheduled order modification failed: %w", err)
	}
	return result.Message, nil
}

// CancelScheduledOrder cancels a pending scheduled order (DELETE /order/scheduled/{orderNo}).
func (c *Client) CancelScheduledOrder(orderNo string) error {
	if err := c.scheduledOrderCall("/order/scheduled/"+orderNo, "DELETE", nil, nil); err != nil {
		return fmt.Errorf("scheduled order cancellation failed: %w", err)
	}
	return nil
}

// CancelScheduledOrders cancels 1 to 50 pending scheduled orders (DELETE /order/scheduled).
// The result maps each order number to its outcome, for example
// "order cancelled successfully" or "order already in terminal status".
func (c *Client) CancelScheduledOrders(orderNos []string) (map[string]string, error) {
	var result struct {
		Statuses map[string]string `json:"statuses"`
	}
	body := struct {
		IDs []string `json:"ids"`
	}{orderNos}
	if err := c.scheduledOrderCall("/order/scheduled", "DELETE", body, &result); err != nil {
		return nil, fmt.Errorf("scheduled orders cancellation failed: %w", err)
	}
	return result.Statuses, nil
}

// scheduledOrderCall sends body (if any) as JSON and decodes the response "data" into out (if any).
func (c *Client) scheduledOrderCall(endpoint, method string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	resp, err := c.request(endpoint, method, payload)
	if err != nil {
		return err
	}
	var result struct {
		Status  string          `json:"status"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(resp, &result); err != nil {
		return err
	}
	if result.Status != "success" {
		return fmt.Errorf("status %q: %s", result.Status, result.Message)
	}
	if out == nil || len(result.Data) == 0 {
		return nil
	}
	return json.Unmarshal(result.Data, out)
}
