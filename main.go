// defi-searcher — main.go
// Entry point for the Solana stablecoin depeg searcher.
//
// Pipeline:
//   1. Start Helius WebSocket feed (pool account subscriptions).
//   2. Start Pyth Hermes oracle price feed.
//   3. Start Binance + Coinbase CEX price feeds (for A-7).
//   4. Start the Detector (three-stage filter + Type A/B/C/D classifier).
//   5. Start the Executor (arbitrage evaluation + Jito bundle submission).
//   6. Start the risk layer (circuit breaker, black-swan detector).
//   7. Serve Prometheus metrics on :9090.
//   8. Block until SIGINT/SIGTERM.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"defi-searcher/arb"
	"defi-searcher/config"
	"defi-searcher/detector"
	"defi-searcher/feed"
	"defi-searcher/jito"
	"defi-searcher/monitor"
	"defi-searcher/risk"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	log.Println("[main] starting defi-searcher")

	// ── Context with graceful shutdown ────────────────────────────────────────
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		log.Printf("[main] received signal %s — shutting down", sig)
		cancel()
	}()

	// ── Prometheus metrics ────────────────────────────────────────────────────
	metrics := monitor.NewMetrics()
	monitor.ServeHTTP(":9090")
	log.Println("[main] Prometheus metrics on :9090/metrics")
	_ = metrics

	// ── Telegram alerter ──────────────────────────────────────────────────────
	alerter := monitor.NewTelegramAlerter(config.TelegramBotToken, config.TelegramChatID)

	// ── Logger ────────────────────────────────────────────────────────────────
	logger, err := monitor.NewLogger("./logs")
	if err != nil {
		log.Fatalf("[main] logger init: %v", err)
	}
	defer logger.Close()

	// ── Pool configurations ───────────────────────────────────────────────────
	// Verified pool addresses — see config/config.go for on-chain verification notes.
	pools := []feed.PoolConfig{
		{
			Address: config.PoolOrcaUSDCUSDT,
			DEX:     feed.DEXOrcaWhirlpool,
			TokenA:  config.MintUSDC,
			TokenB:  config.MintUSDT,
			Label:   "USDC/USDT Orca Whirlpool",
		},
		{
			Address: config.PoolMeteoraDLMMUSDCUSDT,
			DEX:     feed.DEXMeteoraDLMM,
			TokenA:  config.MintUSDC,
			TokenB:  config.MintUSDT,
			Label:   "USDC/USDT Meteora DLMM",
		},
		{
			Address: config.PoolRaydiumCLMMUSDCUSDT,
			DEX:     feed.DEXRaydiumCLMM,
			TokenA:  config.MintUSDC,
			TokenB:  config.MintUSDT,
			Label:   "USDC/USDT Raydium CLMM",
		},
	}

	// ── Risk layer ────────────────────────────────────────────────────────────
	cb := risk.NewCircuitBreaker(5, 10*time.Minute)
	bsd := risk.NewBlackSwanDetector(cb)
	limits := risk.NewLimits(config.MaxSingleTradeUSD, config.DailyLossLimitUSD, 50_000.0)
	_ = limits

	// Health-check goroutine: verify oracle and Helius liveness every 10s.
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				bsd.CheckOracleSilence([]string{"USDC", "USDT"})
				bsd.CheckHeliusAlive()
			}
		}
	}()

	// ── Helius WebSocket feed ─────────────────────────────────────────────────
	helius := feed.NewHeliusClient(config.HeliusWSSMainnet, pools)
	go helius.Run(ctx)

	// ── Pyth oracle feed ──────────────────────────────────────────────────────
	pythFeeds := map[string]string{
		"USDC": config.PythFeedIDUSDCUSD,
		"USDT": config.PythFeedIDUSDTUSD,
		"USDe": config.PythFeedIDUSDEUSD,
	}
	pythFeed := feed.NewPythFeed(pythFeeds, 400*time.Millisecond)
	go pythFeed.Run(ctx)

	// ── CEX feeds (Binance + Coinbase) ────────────────────────────────────────
	binance := feed.NewBinanceClient([]string{"usdcusdt", "usdtusdc"})
	coinbase := feed.NewCoinbaseClient([]string{"USDT-USDC", "USDC-USDT"})
	go binance.Run(ctx)
	go coinbase.Run(ctx)

	// ── Detector ──────────────────────────────────────────────────────────────
	det := detector.NewDetector(pools, detector.DefaultConfig())

	// ── Jito client + Executor ────────────────────────────────────────────────
	jitoClient := jito.NewClient(config.JitoBundleEndpoint)
	exec := arb.NewExecutor(config.JupiterAPIKey, config.MinProfitUSD, 150.0, jitoClient)

	// ── CEX-DEX arb engine ────────────────────────────────────────────────────
	profitEng := arb.NewEngine(config.MinProfitUSD, 150.0)
	cexArb := arb.NewCEXDEXArb(profitEng, 1000.0, false)

	// ── Main event loop ───────────────────────────────────────────────────────
	log.Println("[main] pipeline started — monitoring pools")

	for {
		select {
		case <-ctx.Done():
			log.Println("[main] shutting down")
			return

		// Pool update from Helius → compute price → run depeg filter.
		case update := <-helius.Out:
			bsd.RecordHeliusMessage()
			det.ProcessPoolUpdate(update)

		// Oracle price from Pyth → update detector + black-swan detector.
		case op := <-pythFeed.Out:
			det.UpdateOracle(op.Asset, op.Price)
			bsd.RecordPrice(op.Asset, op.Price)
			log.Printf("[oracle] %s = %.6f ±%.6f (conf)",
				op.Asset, op.Price.InexactFloat64(), op.Confidence.InexactFloat64())

		// Binance CEX price update.
		case cp := <-binance.Out:
			if symbol := cexSymbolToStable(cp.Symbol); symbol != "" {
				cexArb.UpdateCEXPrice(cp, symbol)
			}

		// Coinbase CEX price update.
		case cp := <-coinbase.Out:
			if symbol := cexSymbolToStable(cp.Symbol); symbol != "" {
				cexArb.UpdateCEXPrice(cp, symbol)
			}

		// Depeg event from detector → check risk → execute arb.
		case event := <-det.Events:
			logger.LogDepegEvent(event, "pending")

			if event.Type == detector.TypeC {
				cb.TripForTypeC(event.Stable)
				alerter.AlertTypeC(event.Stable, event.Pool)
				continue
			}

			if cb.IsOpen() {
				log.Printf("[main] circuit open — skipping %s event", event.Stable)
				continue
			}

			go func(e detector.DepegEvent) {
				exec.HandleDepegEvent(ctx, e)
			}(event)
		}
	}
}

// cexSymbolToStable maps a CEX trading symbol to a stablecoin name.
func cexSymbolToStable(symbol string) string {
	switch symbol {
	case "USDCUSDT", "USDT-USDC":
		return "USDT"
	case "USDTUSDC", "USDC-USDT":
		return "USDC"
	default:
		return ""
	}
}
