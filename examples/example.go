// Comprehensive REST + optional WebSocket smoke test for the Go Arrow SDK.
//
// Required env (.env): USER_ID, PASSWORD, TOTP_KEY, APP_ID, APP_SECRET
//
// Optional:
//
//	SDK_DEBUG=1
//	TEST_SYMBOL=RELIANCE-EQ          equity symbol for quotes/margin/candles
//	TEST_INDEX=NIFTY                 index underlying for option chain
//	TEST_EXPIRY=16-JUN-2026          option chain expiry (or first from symbols API)
//	PLACE_ORDER=1                    place a far-from-market limit order
//	SKIP_STREAMS=1 / -no-streams     REST only
//	SKIP_HFT=1                       order stream only (no HFT socket)
//	STREAM_DURATION=30s              cap WebSocket run time
//	HFT_SYMBOLS=NSE.SBIN-EQ          comma-separated HFT symbols
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/arrow-trade/go-arrow/arrow"
	"github.com/joho/godotenv"
)

const logFile = "api_test.log"

var (
	testSymbol    = "RELIANCE-EQ"
	testBSESymbol = "RELIANCE"
	testIndex     = "NIFTY"
	testBSEIndex  = "SENSEX"
	testExpiry    = "16-JUN-2026"
	testMCXFO     = "" // resolved at startup to the nearest live GOLDPETAL future unless TEST_MCXFO_SYMBOL is set
	testMCXToken  = ""

	// placedOrders holds order numbers this run placed, so cleanup never touches other orders.
	placedOrders = map[string]bool{}
)

type apiResult struct {
	API    string `json:"api"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	Error  string `json:"error,omitempty"`
}

func main() {
	_ = godotenv.Load()

	noStreams := flag.Bool("no-streams", false, "skip WebSocket tests")
	streamSec := flag.Int("stream-sec", 0, "optional seconds cap on streams")
	flag.Parse()

	if s := strings.TrimSpace(os.Getenv("TEST_SYMBOL")); s != "" {
		testSymbol = s
	}
	if s := strings.TrimSpace(os.Getenv("TEST_INDEX")); s != "" {
		testIndex = s
	}
	if s := strings.TrimSpace(os.Getenv("TEST_EXPIRY")); s != "" {
		testExpiry = s
	}
	if s := strings.TrimSpace(os.Getenv("TEST_BSE_SYMBOL")); s != "" {
		testBSESymbol = s
	}
	if s := strings.TrimSpace(os.Getenv("TEST_MCXFO_SYMBOL")); s != "" {
		testMCXFO = s
	}

	userID := os.Getenv("USER_ID")
	password := os.Getenv("PASSWORD")
	totpKey := os.Getenv("TOTP_KEY")
	appID := os.Getenv("APP_ID")
	appSecret := os.Getenv("APP_SECRET")
	if userID == "" || password == "" || totpKey == "" || appID == "" || appSecret == "" {
		fmt.Println("Set USER_ID, PASSWORD, TOTP_KEY, APP_ID, APP_SECRET (e.g. in .env)")
		os.Exit(1)
	}

	_ = os.WriteFile(logFile, []byte(fmt.Sprintf("API smoke test %s\n", time.Now().Format(time.RFC3339))), 0o644)

	// Full instrument CSVs (all/nse) take longer than the 10s default.
	client := arrow.NewClientWithTimeout(appID, appSecret, 60*time.Second)
	if truthy(os.Getenv("SDK_DEBUG")) {
		client.SetDebug(true)
	}

	var results []apiResult

	fmt.Printf("Logging in as user=%s appID=%s\n", userID, appID)
	if err := client.AutoLogin(userID, password, totpKey); err != nil {
		fmt.Println("AutoLogin failed:", err)
		os.Exit(1)
	}
	fmt.Println("Login OK, token length:", len(client.GetToken()))

	if testMCXFO == "" {
		sym, tok, err := nearestMCXFuture(client, "GOLDPETAL", time.Now())
		if err != nil {
			fmt.Println("MCXFO symbol lookup failed:", err)
		}
		testMCXFO, testMCXToken = sym, tok
		fmt.Println("MCXFO test symbol:", testMCXFO)
	}

	runAPI("LoginURL", false, &results, func() (any, error) {
		return fmt.Sprintf("https://app.arrow.trade/app/login?appId=%s", appID), nil
	})
	runAPI("GetToken", false, &results, func() (any, error) {
		tok := client.GetToken()
		if tok == "" {
			return nil, fmt.Errorf("empty token after login")
		}
		return fmt.Sprintf("len=%d", len(tok)), nil
	})

	// --- User & portfolio ---
	runAPI("GetUserDetails", false, &results, func() (any, error) {
		return client.GetUserDetails()
	})
	runAPI("GetHoldings", false, &results, func() (any, error) {
		return client.GetHoldings()
	})
	runAPI("GetPositions", false, &results, func() (any, error) {
		return client.GetPositions()
	})
	runAPI("GetLimits", false, &results, func() (any, error) {
		return client.GetLimits()
	})
	runAPI("GetOrderBook", false, &results, func() (any, error) {
		return client.GetOrderBook()
	})
	runAPI("GetTradeBook", false, &results, func() (any, error) {
		return client.GetTradeBook()
	})

	// --- Margin ---
	runAPI("GetMargin (NSE)", false, &results, func() (any, error) {
		return client.GetMargin(arrow.MarginRequest{
			Exchange:         arrow.ExchangeNSE,
			Symbol:           testSymbol,
			Quantity:         "1",
			Price:            "250000",
			Product:          arrow.ProductCNC,
			TransactionType:  arrow.TransactionTypeBuy,
			Order:            arrow.OrderTypeLimit,
			IncludePositions: false,
		})
	})
	runAPI("GetMargin (BSE)", false, &results, func() (any, error) {
		return client.GetMargin(arrow.MarginRequest{
			Exchange:         arrow.ExchangeBSE,
			Symbol:           testBSESymbol,
			Quantity:         "1",
			Price:            "250000",
			Product:          arrow.ProductCNC,
			TransactionType:  arrow.TransactionTypeBuy,
			Order:            arrow.OrderTypeLimit,
			IncludePositions: false,
		})
	})
	runAPI("GetBasketMargin (NSE+BSE+MCXFO)", false, &results, func() (any, error) {
		return client.GetBasketMargin(arrow.BasketMarginRequest{
			Orders: []arrow.MarginRequest{
				{
					Exchange:         arrow.ExchangeNSE,
					Symbol:           testSymbol,
					Quantity:         "1",
					Price:            "250000",
					Product:          arrow.ProductCNC,
					TransactionType:  arrow.TransactionTypeBuy,
					Order:            arrow.OrderTypeLimit,
					IncludePositions: false,
				},
				{
					Exchange:         arrow.ExchangeBSE,
					Symbol:           testBSESymbol,
					Quantity:         "1",
					Price:            "250000",
					Product:          arrow.ProductCNC,
					TransactionType:  arrow.TransactionTypeBuy,
					Order:            arrow.OrderTypeLimit,
					IncludePositions: false,
				},
				{
					Exchange:         arrow.ExchangeMCXFO,
					Symbol:           testMCXFO,
					Quantity:         "1",
					Price:            "14300",
					Product:          arrow.ProductNRML,
					TransactionType:  arrow.TransactionTypeBuy,
					Order:            arrow.OrderTypeLimit,
					IncludePositions: false,
				},
			},
			IncludePositions: false,
		})
	})

	// --- Market data ---
	var eqToken, bseToken, mcxToken string
	runAPI("GetQuote (NSE LTP)", false, &results, func() (any, error) {
		q, err := client.GetQuote(arrow.ExchangeNSE, testSymbol, arrow.InfoQuoteLTP)
		if err != nil {
			return nil, err
		}
		eqToken = tokenFromQuote(q)
		return q, nil
	})
	runAPI("GetQuote (NSE OHLCV)", false, &results, func() (any, error) {
		return client.GetQuote(arrow.ExchangeNSE, testSymbol, arrow.InfoQuoteOHLCV)
	})
	runAPI("GetQuote (NSE FULL)", false, &results, func() (any, error) {
		return client.GetQuote(arrow.ExchangeNSE, testSymbol, arrow.InfoQuoteFull)
	})
	runAPI("GetQuote (BSE LTP)", false, &results, func() (any, error) {
		q, err := client.GetQuote(arrow.ExchangeBSE, testBSESymbol, arrow.InfoQuoteLTP)
		if err != nil {
			return nil, err
		}
		bseToken = tokenFromQuote(q)
		return q, nil
	})
	runAPI("GetQuote (BSE OHLCV)", false, &results, func() (any, error) {
		return client.GetQuote(arrow.ExchangeBSE, testBSESymbol, arrow.InfoQuoteOHLCV)
	})
	runAPI("GetQuote (INDEX NIFTY LTP)", false, &results, func() (any, error) {
		return client.GetQuote(arrow.ExchangeINDEX, testIndex, arrow.InfoQuoteLTP)
	})
	runAPI("GetQuote (INDEX NIFTY OHLCV)", false, &results, func() (any, error) {
		return client.GetQuote(arrow.ExchangeINDEX, testIndex, arrow.InfoQuoteOHLCV)
	})
	runAPI("GetQuote (INDEX SENSEX LTP)", false, &results, func() (any, error) {
		return client.GetQuote(arrow.ExchangeINDEX, testBSEIndex, arrow.InfoQuoteLTP)
	})
	runAPI("GetQuote (INDEX SENSEX OHLCV)", false, &results, func() (any, error) {
		return client.GetQuote(arrow.ExchangeINDEX, testBSEIndex, arrow.InfoQuoteOHLCV)
	})
	runAPI("GetQuote (MCXFO LTP)", false, &results, func() (any, error) {
		q, err := client.GetQuote(arrow.ExchangeMCXFO, testMCXFO, arrow.InfoQuoteLTP)
		if err != nil {
			return nil, err
		}
		mcxToken = tokenFromQuote(q)
		return q, nil
	})
	runAPI("GetQuote (MCXFO OHLCV)", false, &results, func() (any, error) {
		return client.GetQuote(arrow.ExchangeMCXFO, testMCXFO, arrow.InfoQuoteOHLCV)
	})
	runAPI("GetQuote (MCXFO FULL)", false, &results, func() (any, error) {
		return client.GetQuote(arrow.ExchangeMCXFO, testMCXFO, arrow.InfoQuoteFull)
	})
	runAPI("GetQuotes (batch LTP)", false, &results, func() (any, error) {
		return client.GetQuotes([]arrow.QuoteInstrument{
			{Exchange: string(arrow.ExchangeNSE), Symbol: testSymbol},
			{Exchange: string(arrow.ExchangeBSE), Symbol: testBSESymbol},
			{Exchange: string(arrow.ExchangeINDEX), Symbol: testIndex},
			{Exchange: string(arrow.ExchangeMCXFO), Symbol: testMCXFO},
		}, arrow.InfoQuoteLTP)
	})

	mcxPrice := "14300"
	if mcxToken != "" {
		if q, err := client.GetQuote(arrow.ExchangeMCXFO, testMCXFO, arrow.InfoQuoteLTP); err == nil {
			if ltp, err := strconv.ParseFloat(fmt.Sprint(q["ltp"]), 64); err == nil && ltp > 0 {
				if ltp > 10_000 {
					ltp /= 100
				}
				mcxPrice = fmt.Sprintf("%.2f", ltp)
			}
		}
	}
	runAPI("GetMargin (MCXFO)", false, &results, func() (any, error) {
		return client.GetMargin(arrow.MarginRequest{
			Exchange:         arrow.ExchangeMCXFO,
			Symbol:           testMCXFO,
			Quantity:         "1",
			Price:            mcxPrice,
			Product:          arrow.ProductNRML,
			TransactionType:  arrow.TransactionTypeBuy,
			Order:            arrow.OrderTypeLimit,
			IncludePositions: false,
		})
	})
	runAPI("GetBasketMargin (MCXFO)", false, &results, func() (any, error) {
		return client.GetBasketMargin(arrow.BasketMarginRequest{
			Orders: []arrow.MarginRequest{{
				Exchange:         arrow.ExchangeMCXFO,
				Symbol:           testMCXFO,
				Quantity:         "1",
				Price:            mcxPrice,
				Product:          arrow.ProductNRML,
				TransactionType:  arrow.TransactionTypeBuy,
				Order:            arrow.OrderTypeLimit,
				IncludePositions: false,
			}},
			IncludePositions: false,
		})
	})

	var ocSymbols arrow.OptionChainSymbolsByCategory
	runAPI("GetAllOptionChainSymbols", false, &results, func() (any, error) {
		syms, err := client.GetAllOptionChainSymbols()
		if err != nil {
			return nil, err
		}
		ocSymbols = syms
		niftyN := 0
		if idx, ok := syms["indices"]; ok {
			niftyN = len(idx["INDEX:"+testIndex])
		}
		return map[string]int{"categories": len(syms), "niftyExpiries": niftyN}, nil
	})

	expiry := testExpiry
	if exs, ok := ocSymbols["indices"]["INDEX:"+testIndex]; ok && len(exs) > 0 {
		expiry = exs[0]
	}
	var optionChain json.RawMessage
	runAPI("GetOptionChain", false, &results, func() (any, error) {
		raw, err := client.GetOptionChain(arrow.OptionChainRequest{
			Underlying: testIndex,
			Exchange:   arrow.ExchangeINDEX,
			Count:      "5",
			Expiry:     expiry,
		})
		if err != nil {
			return nil, err
		}
		optionChain = raw
		return json.RawMessage(raw), nil
	})

	runAPI("GetHolidays", false, &results, func() (any, error) {
		return client.GetHolidays()
	})
	runAPI("GetIndexList", false, &results, func() (any, error) {
		return client.GetIndexList()
	})
	runAPI("GetInstruments (all, first 3 rows)", false, &results, func() (any, error) {
		return firstInstrumentRows(client, arrow.InstrumentSegmentAll, 3)
	})
	runAPI("GetInstruments (nse, first 3 rows)", false, &results, func() (any, error) {
		return firstInstrumentRows(client, arrow.InstrumentSegmentNSE, 3)
	})
	runAPI("GetInstruments (mcx, first 3 rows)", false, &results, func() (any, error) {
		return firstInstrumentRows(client, arrow.InstrumentSegmentMCX, 3)
	})

	toT := time.Now()
	fromT := toT.Add(-14 * 24 * time.Hour)
	fromTS := fromT.Format("2006-01-02T15:04:05")
	toTS := toT.Format("2006-01-02T15:04:05")
	if eqToken == "" {
		eqToken = "3045"
	}
	runAPI("GetCandleData (NSE)", false, &results, func() (any, error) {
		raw, err := client.GetCandleData(arrow.ExchangeNSE, eqToken, "day", fromTS, toTS, false)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	})
	if bseToken == "" {
		bseToken = "500325"
	}
	runAPI("GetCandleData (BSE)", false, &results, func() (any, error) {
		raw, err := client.GetCandleData(arrow.ExchangeBSE, bseToken, "day", fromTS, toTS, false)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	})
	if mcxToken == "" {
		mcxToken = testMCXToken
	}
	runAPI("GetCandleData (MCXFO)", false, &results, func() (any, error) {
		raw, err := client.GetCandleData(arrow.ExchangeMCXFO, mcxToken, "day", fromTS, toTS, true)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	})

	runAPI("GetGreeks", false, &results, func() (any, error) {
		instruments := greeksFromOptionChain(optionChain, 2)
		if len(instruments) == 0 {
			return nil, fmt.Errorf("no option-chain symbols for greeks")
		}
		raw, err := client.GetGreeks(instruments)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	})

	// Order writes place real orders and CancelAllOrders cancels every open order
	// on the account, so they only run with PLACE_ORDER=1.
	placeOrders := truthy(os.Getenv("PLACE_ORDER"))
	if placeOrders {
		runOrderLifecycle(client, "NSE_CM", arrow.ExchangeNSE, testSymbol, arrow.ProductCNC, "1", false, &results)
		runOrderLifecycle(client, "BSE_CM", arrow.ExchangeBSE, testBSESymbol, arrow.ProductCNC, "1", true, &results)
		runOrderLifecycle(client, "MCXFO", arrow.ExchangeMCXFO, testMCXFO, arrow.ProductMIS, "1", true, &results)
	} else {
		fmt.Println("\nSkipping order writes (set PLACE_ORDER=1 to place/modify/cancel test orders).")
	}

	runAPI("GetOrderBook (MCXFO rows)", false, &results, func() (any, error) {
		orders, err := client.GetOrderBook()
		if err != nil {
			return nil, err
		}
		return filterMCXFOOrders(orders), nil
	})
	runAPI("GetPositions (MCXFO rows)", false, &results, func() (any, error) {
		pos, err := client.GetPositions()
		if err != nil {
			return nil, err
		}
		return filterMCXFOPositions(pos), nil
	})
	runAPI("GetTradeBook (MCXFO rows)", false, &results, func() (any, error) {
		trades, err := client.GetTradeBook()
		if err != nil {
			return nil, err
		}
		return filterMCXFOTrades(trades), nil
	})

	var nfoNo, bfoNo string
	if placeOrders {
		runAPI("PlaceOrder (NFO ATM call)", true, &results, func() (any, error) {
			resp, err := placeFOLimitBuy(client, ocSymbols, arrow.ExchangeNFO, testIndex, "INDEX:"+testIndex, "NIFTY", "65")
			if err != nil {
				return nil, err
			}
			nfoNo = resp.Data.OrderNo
			placedOrders[nfoNo] = true
			return resp, nil
		})
		if nfoNo != "" {
			runAPI("GetOrder (NFO)", false, &results, func() (any, error) {
				return requireOrderNotPending(client, nfoNo)
			})
		}
		runAPI("PlaceOrder (BFO ATM call)", true, &results, func() (any, error) {
			resp, err := placeFOLimitBuy(client, ocSymbols, arrow.ExchangeBFO, testBSEIndex, "INDEX:"+testBSEIndex, "SENSEX", "20")
			if err != nil {
				return nil, err
			}
			bfoNo = resp.Data.OrderNo
			placedOrders[bfoNo] = true
			return resp, nil
		})
		if bfoNo != "" {
			runAPI("GetOrder (BFO)", false, &results, func() (any, error) {
				return requireOrderNotPending(client, bfoNo)
			})
		}

		// CancelAllOrders cancels every open order on the account, so it only runs
		// when all open orders are ones this run placed.
		foreign := foreignOpenOrders(client)
		runAPI("CancelAllOrders", len(foreign) > 0, &results, func() (any, error) {
			if len(foreign) > 0 {
				return nil, fmt.Errorf("skipped: account has open orders this run did not place: %v", foreign)
			}
			return "ok", client.CancelAllOrders()
		})
	}

	saved := client.GetToken()
	runAPI("InvalidateSession", false, &results, func() (any, error) {
		client.SetToken("")
		if client.GetToken() != "" {
			return nil, fmt.Errorf("token still set")
		}
		client.SetToken(saved)
		return "session cleared and restored", nil
	})

	failed := printSummary(results)

	skipStreams := *noStreams || truthy(os.Getenv("SKIP_STREAMS"))
	if skipStreams {
		fmt.Println("\nSkipping WebSockets (unset SKIP_STREAMS / omit -no-streams to test streams).")
		if failed > 0 {
			os.Exit(1)
		}
		return
	}
	runStreams(client, *streamSec)
	if failed > 0 {
		os.Exit(1)
	}
}

func runAPI(name string, optional bool, results *[]apiResult, fn func() (any, error)) {
	fmt.Printf("\n%s %s\n%s\n", strings.Repeat("=", 60), name, strings.Repeat("=", 60))
	v, err := fn()
	entry := apiResult{API: name}
	if err != nil {
		if optional {
			entry.Status = "SKIP"
			entry.Error = err.Error()
			fmt.Printf("⊘ SKIP: %v\n", err)
		} else {
			entry.Status = "FAIL"
			entry.Error = err.Error()
			fmt.Printf("✗ FAIL: %v\n", err)
		}
	} else {
		entry.Status = "OK"
		entry.Detail = truncateJSON(v, 600)
		fmt.Printf("✓ OK\n%s\n", entry.Detail)
	}
	*results = append(*results, entry)
	appendLog(entry)
}

func appendLog(entry apiResult) {
	line, _ := json.Marshal(entry)
	f, err := os.OpenFile(logFile, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

func printSummary(results []apiResult) int {
	ok, fail, skip := 0, 0, 0
	for _, r := range results {
		switch r.Status {
		case "OK":
			ok++
		case "FAIL":
			fail++
		case "SKIP":
			skip++
		}
	}
	fmt.Printf("\n%s\nSUMMARY: %d passed, %d failed, %d skipped (of %d)\n%s\n",
		strings.Repeat("=", 60), ok, fail, skip, len(results), strings.Repeat("=", 60))
	for _, r := range results {
		fmt.Printf("  [%s] %s\n", r.Status, r.API)
	}
	return fail
}

func truncateJSON(v any, max int) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		b = []byte(fmt.Sprint(v))
	}
	if len(b) <= max {
		return string(b)
	}
	return string(b[:max]) + fmt.Sprintf("\n... (%d more chars)", len(b)-max)
}

func truthy(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return s == "1" || s == "true" || s == "yes"
}

func isStanding(status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "OPEN", "TRIGGER_PENDING", "PARTIALLY_FILLED":
		return true
	default:
		return false
	}
}

func isPending(status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "PENDING", "PENDINGNEW", "PENDING_NEW":
		return true
	default:
		return false
	}
}

func errIfPending(orderNo, status string) error {
	if !isPending(status) {
		return nil
	}
	return fmt.Errorf("order %s stuck in %s: exchange connectivity binary is down", orderNo, status)
}

func safeLimitPrice(client *arrow.Client, symbol string) string {
	q, err := client.GetQuote(arrow.ExchangeNSE, symbol, arrow.InfoQuoteLTP)
	if err != nil {
		return "100"
	}
	ltp, _ := strconv.ParseFloat(fmt.Sprint(q["ltp"]), 64)
	if ltp > 10_000 {
		ltp /= 100
	}
	price := ltp * 0.5
	if price < 1 {
		price = 1
	}
	return fmt.Sprintf("%.0f", price*100)
}

func firstInstrumentRows(client *arrow.Client, segment arrow.InstrumentSegment, n int) ([][]string, error) {
	rows, err := client.GetInstruments(segment)
	if err != nil {
		return nil, err
	}
	if len(rows) < n {
		n = len(rows)
	}
	return rows[:n], nil
}

func isMCXFORow(exchange, symbol string) bool {
	ex := strings.ToUpper(strings.TrimSpace(exchange))
	sym := strings.ToUpper(strings.TrimSpace(symbol))
	return ex == "MCXFO" || ex == "MCX" || strings.HasPrefix(sym, "GOLDPETAL")
}

func filterMCXFOOrders(orders []arrow.OrderDetails) []arrow.OrderDetails {
	out := []arrow.OrderDetails{}
	for _, o := range orders {
		if isMCXFORow(o.Exchange, o.Symbol) {
			out = append(out, o)
		}
	}
	return out
}

func filterMCXFOPositions(pos []arrow.Position) []arrow.Position {
	out := []arrow.Position{}
	for _, p := range pos {
		if isMCXFORow(p.Exchange, p.Symbol) {
			out = append(out, p)
		}
	}
	return out
}

func filterMCXFOTrades(trades []arrow.Trade) []arrow.Trade {
	out := []arrow.Trade{}
	for _, t := range trades {
		if isMCXFORow(t.Exchange, t.Symbol) {
			out = append(out, t)
		}
	}
	return out
}

func limitPriceFor(client *arrow.Client, exchange arrow.Exchange, symbol string) string {
	q, err := client.GetQuote(exchange, symbol, arrow.InfoQuoteLTP)
	if err != nil {
		return "100"
	}
	ltp, _ := strconv.ParseFloat(fmt.Sprint(q["ltp"]), 64)
	if ltp > 10_000 {
		ltp /= 100
	}
	price := ltp * 0.5
	if price < 1 {
		price = 1
	}
	if exchange == arrow.ExchangeMCXFO {
		return fmt.Sprintf("%.0f", price)
	}
	return fmt.Sprintf("%.0f", price*100)
}

func runOrderLifecycle(client *arrow.Client, label string, exchange arrow.Exchange, symbol string, product arrow.Product, quantity string, optional bool, results *[]apiResult) {
	price := limitPriceFor(client, exchange, symbol)
	order := arrow.OrderRequest{
		Exchange:         string(exchange),
		Symbol:           symbol,
		Quantity:         quantity,
		Product:          string(product),
		TransactionType:  string(arrow.TransactionTypeBuy),
		OrderType:        string(arrow.OrderTypeLimit),
		Price:            price,
		Validity:         string(arrow.ValidityDAY),
		MarketProtection: exchange == arrow.ExchangeNSE,
	}
	var orderNo string
	runAPI("PlaceOrder ("+label+")", optional, results, func() (any, error) {
		resp, err := client.PlaceOrder("regular", order)
		if err != nil {
			return nil, err
		}
		orderNo = resp.Data.OrderNo
		placedOrders[orderNo] = true
		return resp, nil
	})
	if orderNo == "" {
		return
	}
	// PENDING is always a required failure: the exchange-connectivity binary is down.
	runAPI("GetOrder ("+label+")", false, results, func() (any, error) {
		details, err := client.GetOrder(orderNo)
		if err != nil {
			return nil, err
		}
		status := ""
		if details != nil && len(details.Data) > 0 {
			status = details.Data[0].OrderStatus
		}
		if err := errIfPending(orderNo, status); err != nil {
			return nil, err
		}
		return details, nil
	})
	details, err := client.GetOrder(orderNo)
	if err != nil || details == nil {
		return
	}
	id := orderNo
	status := ""
	if len(details.Data) > 0 {
		if details.Data[0].ID != "" {
			id = details.Data[0].ID
		}
		placedOrders[id] = true
		status = details.Data[0].OrderStatus
	}
	if isPending(status) {
		return
	}
	if !isStanding(status) {
		fmt.Printf("\n⊘ ModifyOrder/CancelOrder (%s) skipped (status: %s)\n", label, status)
		return
	}
	mod := order
	if p, err := strconv.ParseFloat(price, 64); err == nil && p > 1 {
		mod.Price = fmt.Sprintf("%.0f", p-1)
	}
	runAPI("ModifyOrder ("+label+")", true, results, func() (any, error) {
		return client.ModifyOrder("regular", id, mod)
	})
	runAPI("CancelOrder ("+label+")", true, results, func() (any, error) {
		return "cancelled", client.CancelOrder("regular", id)
	})
}

func requireOrderNotPending(client *arrow.Client, orderNo string) (*arrow.OrderDetailsResponse, error) {
	details, err := client.GetOrder(orderNo)
	if err != nil {
		return nil, err
	}
	status := ""
	if details != nil && len(details.Data) > 0 {
		status = details.Data[0].OrderStatus
	}
	if err := errIfPending(orderNo, status); err != nil {
		return nil, err
	}
	return details, nil
}

func placeFOLimitBuy(client *arrow.Client, oc arrow.OptionChainSymbolsByCategory, exchange arrow.Exchange, index, ocKey, prefix, quantity string) (*arrow.OrderResponse, error) {
	exs := oc["indices"][ocKey]
	if len(exs) == 0 {
		return nil, fmt.Errorf("no expiries for %s", ocKey)
	}
	q, err := client.GetQuote(arrow.ExchangeINDEX, index, arrow.InfoQuoteLTP)
	if err != nil {
		return nil, err
	}
	ltp, _ := strconv.ParseFloat(fmt.Sprint(q["ltp"]), 64)
	if ltp > 10_000 {
		ltp /= 100
	}
	strike := int(ltp) - int(ltp)%100
	parts := strings.Split(exs[0], "-")
	if len(parts) != 3 {
		return nil, fmt.Errorf("bad expiry %q", exs[0])
	}
	year := parts[2]
	if len(year) == 4 {
		year = year[2:]
	}
	symbol := fmt.Sprintf("%s%s%s%sC%d", prefix, parts[0], parts[1], year, strike)
	price := limitPriceFor(client, exchange, symbol)
	return client.PlaceOrder("regular", arrow.OrderRequest{
		Exchange:        string(exchange),
		Symbol:          symbol,
		Quantity:        quantity,
		Product:         string(arrow.ProductNRML),
		TransactionType: string(arrow.TransactionTypeBuy),
		OrderType:       string(arrow.OrderTypeLimit),
		Price:           price,
		Validity:        string(arrow.ValidityDAY),
	})
}

func runStreams(client *arrow.Client, streamSec int) {
	var dur time.Duration
	if streamSec > 0 {
		dur = time.Duration(streamSec) * time.Second
	} else if d := strings.TrimSpace(os.Getenv("STREAM_DURATION")); d != "" {
		if parsed, err := time.ParseDuration(d); err == nil {
			dur = parsed
		}
	}

	logPath := strings.TrimSpace(os.Getenv("HFT_LOG_FILE"))
	if logPath == "" {
		logPath = "hft-stream.log"
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Println("open stream log:", err)
		return
	}
	defer logFile.Close()
	streamLog := log.New(io.MultiWriter(os.Stdout, logFile), "", log.LstdFlags|log.Lmicroseconds)

	skipHFT := truthy(os.Getenv("SKIP_HFT"))
	var streams *arrow.ArrowStreams
	var dsOnly *arrow.DataStream
	if skipHFT {
		streams, err = client.NewStreams()
	} else {
		streams, err = client.NewStreamsWithHFT()
		if err != nil {
			streamLog.Printf("HFT unavailable, falling back to order + ds: %v", err)
			streams, err = client.NewStreams()
		} else if ds, dsErr := client.ConnectDataStream(); dsErr == nil {
			dsOnly = ds
		} else {
			streamLog.Printf("ds stream unavailable: %v", dsErr)
		}
	}
	if err != nil {
		streamLog.Printf("streams connect error: %v", err)
		return
	}
	defer streams.Close()
	if dsOnly != nil {
		defer dsOnly.Close()
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var ctx context.Context
	var cancel context.CancelFunc
	if dur > 0 {
		ctx, cancel = context.WithTimeout(sigCtx, dur)
	} else {
		ctx = sigCtx
		cancel = func() {}
	}
	defer cancel()

	streamLog.Println("WebSocket smoke test started (order updates + optional HFT + ds LTP)")

	go streams.OrderStream.ReadUpdates(ctx, func(update map[string]any) {
		streamLog.Printf("order update: %+v", update)
	}, func(err error) {
		streamLog.Printf("order stream ended: %v", err)
	})

	// Standard ds.arrow.trade token stream (LTP subscribe).
	ds := streams.DataStream
	if ds == nil {
		ds = dsOnly
	}
	if ds != nil {
		if tok := instrumentTokenFromEnv(); tok > 0 {
			if err := ds.Subscribe(arrow.StreamModeLTP, []int32{tok}); err != nil {
				streamLog.Printf("ds subscribe error: %v", err)
			} else {
				streamLog.Printf("ds subscribed LTP token=%d", tok)
				go ds.ReadTicks(ctx, func(tick arrow.MarketTick) {
					streamLog.Printf("ds tick: token=%d ltp=%d mode=%s", tick.Token, tick.LTP, tick.Mode)
				}, func(err error) {
					streamLog.Printf("ds stream ended: %v", err)
				})
			}
		}
	}

	if streams.HFTDataStream != nil {
		hftSyms := parseHFTSymbols(os.Getenv("HFT_SYMBOLS"), []string{"NSE.SBIN-EQ"})
		latency := 50
		if ls := strings.TrimSpace(os.Getenv("HFT_LATENCY_MS")); ls != "" {
			if n, e := strconv.Atoi(ls); e == nil && n > 0 {
				latency = n
			}
		}
		if err := streams.HFTDataStream.SubscribeHFTSymbols("ltpc", hftSyms, latency); err != nil {
			streamLog.Printf("HFT subscribe error: %v", err)
		} else {
			streamLog.Printf("HFT subscribed symbols=%v latency_ms=%d", hftSyms, latency)
			go streams.HFTDataStream.ReadHFT(ctx,
				func(t arrow.HFTLTPTick) {
					streamLog.Printf("HFT LTP: token=%d ltp=%d", t.Token, t.LTP)
				},
				func(t arrow.HFTFullTick) {
					streamLog.Printf("HFT full: token=%d ltp=%d", t.Token, t.LTP)
				},
				func(t arrow.HFTCASTick) {
					streamLog.Printf("HFT CAS: token=%d iep=%d imb=%d phase=%d", t.Token, t.IndicativePx, t.ImbalanceQty, t.Phase)
				},
				func(r arrow.HFTResponsePacket) {
					streamLog.Printf("HFT response: code=%q ok=%d", r.ErrorCode, r.SuccessCount)
				},
				func(err error) {
					streamLog.Printf("HFT stream ended: %v", err)
				},
			)
		}
	}

	<-ctx.Done()
	streamLog.Printf("streams stopped: %v", ctx.Err())
}

// nearestMCXFuture returns the trading symbol and token of the earliest
// unexpired future for underlying, e.g. GOLDPETAL30NOV26F.
func nearestMCXFuture(client *arrow.Client, underlying string, now time.Time) (string, string, error) {
	rows, err := client.GetInstruments(arrow.InstrumentSegmentMCX)
	if err != nil {
		return "", "", err
	}
	if len(rows) == 0 {
		return "", "", fmt.Errorf("empty mcx instrument list")
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[h] = i
	}
	ts, tok := col["TradingSymbol"], col["Token"]
	today := now.Truncate(24 * time.Hour)
	var best, bestTok string
	var bestExp time.Time
	for _, r := range rows[1:] {
		if len(r) <= ts || len(r) <= tok {
			continue
		}
		sym := r[ts]
		// Futures look like <UNDERLYING><DDMONYY>F.
		if !strings.HasPrefix(sym, underlying) || !strings.HasSuffix(sym, "F") || len(sym) != len(underlying)+8 {
			continue
		}
		exp, err := time.Parse("02Jan06", sym[len(underlying):len(sym)-1])
		if err != nil || exp.Before(today) {
			continue
		}
		if best == "" || exp.Before(bestExp) {
			best, bestTok, bestExp = sym, r[tok], exp
		}
	}
	if best == "" {
		return "", "", fmt.Errorf("no live %s future in mcx instruments", underlying)
	}
	return best, bestTok, nil
}

// foreignOpenOrders lists open order IDs this run did not place. A failed order-book
// read counts as foreign, so cleanup is skipped rather than guessing.
func foreignOpenOrders(client *arrow.Client) []string {
	orders, err := client.GetOrderBook()
	if err != nil {
		return []string{"orderbook error: " + err.Error()}
	}
	var out []string
	for _, o := range orders {
		if (isStanding(o.OrderStatus) || isPending(o.OrderStatus)) && !placedOrders[o.ID] {
			out = append(out, o.ID)
		}
	}
	return out
}

func tokenFromQuote(q map[string]any) string {
	switch v := q["token"].(type) {
	case float64:
		return strconv.FormatInt(int64(v), 10)
	case json.Number:
		return v.String()
	case string:
		return strings.TrimSpace(v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	default:
		if v == nil {
			return ""
		}
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func instrumentTokenFromEnv() int32 {
	if s := strings.TrimSpace(os.Getenv("TEST_CANDLE_EQ_TOKEN")); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			return int32(n)
		}
	}
	return 3045
}

func greeksFromOptionChain(raw json.RawMessage, limit int) []arrow.GreeksInstrument {
	if len(raw) == 0 || limit <= 0 {
		return nil
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil
	}
	var out []arrow.GreeksInstrument
	seen := map[string]bool{}
	for _, row := range rows {
		sym := stringField(row, "symbol", "tradingSymbol")
		if sym == "" || seen[sym] {
			continue
		}
		ex := stringField(row, "exchange")
		if ex == "" {
			ex = string(arrow.ExchangeNFO)
		}
		seen[sym] = true
		out = append(out, arrow.GreeksInstrument{Exchange: ex, Symbol: sym})
		if len(out) >= limit {
			break
		}
	}
	return out
}

func stringField(row map[string]any, keys ...string) string {
	for _, key := range keys {
		if v, ok := row[key]; ok {
			s := strings.TrimSpace(fmt.Sprint(v))
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func parseHFTSymbols(raw string, defaults []string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		out := make([]string, len(defaults))
		copy(out, defaults)
		return out
	}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		out = make([]string, len(defaults))
		copy(out, defaults)
	}
	return out
}
