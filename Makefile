# Live smoke test: login, call every SDK API, print pass/fail summary.
# Requires USER_ID, PASSWORD, TOTP_KEY, APP_ID, APP_SECRET in .env.
# PLACES REAL ORDERS (limit buys ~50% below LTP on NSE, BSE, MCXFO, NFO, BFO), then
# modifies/cancels them. CancelAllOrders runs only if every open order was placed by this run.
# Streams are skipped. Exit code is 1 if any required API fails.
run:
	@SKIP_STREAMS=1 PLACE_ORDER=1 go run examples/example.go

# Read-only variant of run: no orders.
test:
	@SKIP_STREAMS=1 PLACE_ORDER=0 go run examples/example.go

debug:
	SDK_DEBUG=1 make test


hft:
	HFT_MODE=full go run ./examples/hft.go

# Normal data stream (wss://ds.arrow.trade) bulk subscribe. Default 3000 NSE CM tokens, LTP.
# Optional: DS_SYMBOL_LIMIT=3000 DS_MODE=ltp|ltpc|quote|full DS_VERBOSE=1
ds:
	DS_MODE=ltp go run ./examples/ds.go

# Closing Auction Session full-mode check (equities + nearest ATM CE/PE).
# Runs continuously until Ctrl+C. Optional: CAS_SYMBOLS=... CAS_DURATION=120
cas:
	@go run ./examples/cas.go

# NIFTY 50 index ticks from the HFT feed (token 26000, exch_seg 1). Ctrl+C to stop.
nifty:
	@go run ./examples/nifty_hft.go
