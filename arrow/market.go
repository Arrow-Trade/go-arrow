package arrow

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

type GenericResponse[T any] struct {
	Data   T      `json:"data"`
	Status string `json:"status"`
}

type BasketMarginRequest struct {
	Orders           []MarginRequest `json:"orders"`
	IncludePositions bool            `json:"includePositions"`
}

func (c *Client) GetBasketMargin(req BasketMarginRequest) (map[string]any, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	resp, err := c.request("/margin/basket", "POST", payload)
	if err != nil {
		return nil, err
	}
	var result GenericResponse[map[string]any]
	if err := json.Unmarshal(resp, &result); err != nil {
		return nil, err
	}
	if result.Status != "success" {
		return nil, fmt.Errorf("basket margin failed with status: %s", result.Status)
	}
	if result.Data == nil {
		return map[string]any{}, nil
	}
	return result.Data, nil
}

// GreeksInstrument is one element of POST /info/greeks (exchange + trading symbol).
type GreeksInstrument struct {
	Exchange string `json:"exchange"`
	Symbol   string `json:"symbol"`
}

// GetGreeks posts [{exchange, symbol}, ...] to /info/greeks.
func (c *Client) GetGreeks(instruments []GreeksInstrument) (json.RawMessage, error) {
	payload, err := json.Marshal(instruments)
	if err != nil {
		return nil, err
	}
	resp, err := c.request("/info/greeks", "POST", payload)
	if err != nil {
		return nil, err
	}
	var result GenericResponse[json.RawMessage]
	if err := json.Unmarshal(resp, &result); err != nil {
		return nil, err
	}
	if result.Status != "success" {
		return nil, fmt.Errorf("greeks retrieval failed with status: %s", result.Status)
	}
	return result.Data, nil
}

type OptionChainRequest struct {
	Underlying string   `json:"underlying"`
	Exchange   Exchange `json:"exchange"`
	Count      string   `json:"count"`
	Expiry     string   `json:"expiry"`
	Depth      string   `json:"depth,omitempty"`  // "1" adds the best bid and ask to every option; empty for none.
	Greeks     bool     `json:"greeks,omitempty"` // true adds IV, delta, gamma, theta and vega to every option.
}

func (c *Client) GetOptionChain(req OptionChainRequest) (json.RawMessage, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	resp, err := c.request("/info/option-chain", "POST", payload)
	if err != nil {
		return nil, err
	}
	var result GenericResponse[json.RawMessage]
	if err := json.Unmarshal(resp, &result); err != nil {
		return nil, err
	}
	if result.Status != "success" {
		return nil, fmt.Errorf("option chain retrieval failed with status: %s", result.Status)
	}
	return result.Data, nil
}

// OptionChainSymbolsByCategory is the object under response "data" for option-chain symbol listings.
// Keys are categories (e.g. "equity", "indices"); values map listing ids such as "NSE:RELIANCE-EQ"
// or "INDEX:NIFTY" to available expiry date strings.
type OptionChainSymbolsByCategory map[string]map[string][]string

// GetAllOptionChainSymbols fetches all option-chain symbol listings and expiries (GET /info/option-chain-symbols/all).
func (c *Client) GetAllOptionChainSymbols() (OptionChainSymbolsByCategory, error) {
	resp, err := c.request("/info/option-chain-symbols/all", "GET", nil)
	if err != nil {
		return nil, err
	}
	var result GenericResponse[OptionChainSymbolsByCategory]
	if err := json.Unmarshal(resp, &result); err != nil {
		return nil, err
	}
	if result.Status != "success" {
		return nil, fmt.Errorf("option chain symbols retrieval failed with status: %s", result.Status)
	}
	if result.Data == nil {
		return OptionChainSymbolsByCategory{}, nil
	}
	return result.Data, nil
}

// HolidaysData is the object under "data" for GET /info/holidays.
type HolidaysData struct {
	Holidays           map[string]string          `json:"holidays"`
	SpecialTradingDays map[string]json.RawMessage `json:"specialTradingDays"`
}

func (c *Client) GetHolidays() (*HolidaysData, error) {
	resp, err := c.request("/info/holidays", "GET", nil)
	if err != nil {
		return nil, err
	}
	var result GenericResponse[HolidaysData]
	if err := json.Unmarshal(resp, &result); err != nil {
		return nil, err
	}
	if result.Status != "success" {
		return nil, fmt.Errorf("holiday retrieval failed with status: %s", result.Status)
	}
	return &result.Data, nil
}

func (c *Client) GetIndexList() ([]map[string]any, error) {
	resp, err := c.request("/info/index-list", "GET", nil)
	if err != nil {
		return nil, err
	}
	var result GenericResponse[[]map[string]any]
	if err := json.Unmarshal(resp, &result); err != nil {
		return nil, err
	}
	if result.Status != "success" {
		return nil, fmt.Errorf("index list retrieval failed with status: %s", result.Status)
	}
	return result.Data, nil
}

type InstrumentSegment string

const (
	InstrumentSegmentAll     InstrumentSegment = "all"
	InstrumentSegmentNSE     InstrumentSegment = "nse"
	InstrumentSegmentBSE     InstrumentSegment = "bse"
	InstrumentSegmentMCX     InstrumentSegment = "mcx"
	InstrumentSegmentIndices InstrumentSegment = "indices"
)

func (c *Client) GetInstrumentsCSV(segment InstrumentSegment) (string, error) {
	path := "/" + strings.ToLower(string(segment))
	if segment == "" {
		path = "/all"
	}
	resp, err := c.request(path, "GET", nil)
	if err != nil {
		return "", err
	}
	return string(resp), nil
}

func (c *Client) GetInstruments(segment InstrumentSegment) ([][]string, error) {
	csvText, err := c.GetInstrumentsCSV(segment)
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(strings.NewReader(csvText))
	return r.ReadAll()
}

// historicalBaseURL is the Historical Data API host; a variable so tests can point it at a stub.
var historicalBaseURL = "https://historical-api.arrow.trade"

// HistoricalRequest is the body of POST https://historical-api.arrow.trade/.
// Cash segments (NSECM, BSECM) set Symbol without the series, e.g. "SBIN".
// F&O segments (NSEFO, BSEFO, MCXFO) set Underlying, Expiry ("DD-Mon-YYYY") and
// OptionType ("CE", "PE", or "XX" for futures), plus Strike in paise for options.
// From and To are "YYYY-MM-DDTHH:MM:SS" in IST. Fields applies only to Interval "second".
type HistoricalRequest struct {
	ExchangeSegment string   `json:"exchangeSegment"`
	Interval        string   `json:"interval"`
	From            string   `json:"from"`
	To              string   `json:"to"`
	Symbol          string   `json:"symbol,omitempty"`
	Underlying      string   `json:"underlying,omitempty"`
	Expiry          string   `json:"expiry,omitempty"`
	OptionType      string   `json:"optionType,omitempty"`
	Strike          int64    `json:"strike,omitempty"`
	OI              bool     `json:"oi,omitempty"`
	Fields          []string `json:"fields,omitempty"`
}

// HistoricalContractsRequest is the body of POST https://historical-api.arrow.trade/contracts.
// To may be at most one month after From. Without Underlying, All=false returns index underlyings only.
type HistoricalContractsRequest struct {
	ExchangeSegment string `json:"exchangeSegment"`
	From            string `json:"from"`
	To              string `json:"to"`
	Underlying      string `json:"underlying,omitempty"`
	All             bool   `json:"all,omitempty"`
}

// HistoricalExpiry lists the strikes (in paise) traded for one expiry, and whether a future exists.
type HistoricalExpiry struct {
	CE  []int64 `json:"CE"`
	PE  []int64 `json:"PE"`
	FUT bool    `json:"FUT"`
}

// GetHistoricalData fetches candles via POST https://historical-api.arrow.trade/.
// The body is returned as-is: a JSON array of [time, open, high, low, close, volume(, oi)] rows,
// or of objects for Interval "second" with Fields set. Prices are in paise.
// See https://docs.arrow.trade/rest-api/historical-candle-data/
func (c *Client) GetHistoricalData(req HistoricalRequest) (json.RawMessage, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	resp, err := c.rawRequestAuth(historicalBaseURL+"/", "POST", payload)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimSpace(resp)), nil
}

// GetHistoricalContracts lists F&O contracts with a day candle in the range,
// keyed by underlying, then expiry ("YYYY-MM-DD").
func (c *Client) GetHistoricalContracts(req HistoricalContractsRequest) (map[string]map[string]HistoricalExpiry, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	resp, err := c.rawRequestAuth(historicalBaseURL+"/contracts", "POST", payload)
	if err != nil {
		return nil, err
	}
	var out map[string]map[string]HistoricalExpiry
	if err := json.Unmarshal(resp, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetCandleData calls the Historical Data API (GET /candle/:exchange/:token/:interval).
//
// Deprecated: the GET endpoint is retired on 1 January 2027. Use GetHistoricalData.
// Query parameters from and to must be in yyyy-MM-ddTHH:mm:ss form; oi adds oi=1 (NFO only, extra OHLC field in each row).
// On success the body is a JSON array of candle rows (arrays), as in the docs — not the usual REST {data,status} envelope.
// On failure the HTTP API may return 4xx JSON such as {"status":"error","errorMessage":"invalid token","errorCode":"BadRequestError"}:
// that means the exchange/token pair is not recognised (wrong segment or expired derivatives token), not a client-side parse error.
// See https://docs.arrow.trade/rest-api/historical-candle-data/
func (c *Client) GetCandleData(exchange Exchange, token, interval, fromTimestamp, toTimestamp string, oi bool) (json.RawMessage, error) {
	base := historicalBaseURL
	q := url.Values{}
	q.Set("from", fromTimestamp)
	q.Set("to", toTimestamp)
	if oi {
		q.Set("oi", "1")
	}
	ex := strings.ToLower(string(exchange))
	// Historical API accepts mcx / nse / bse — not mcxfo.
	if ex == "mcxfo" {
		ex = "mcx"
	}
	endpoint := fmt.Sprintf("%s/candle/%s/%s/%s?%s", base, ex, token, interval, q.Encode())
	resp, err := c.rawRequestAuth(endpoint, "GET", nil)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimSpace(resp)), nil
}
