//go:build ignore
// +build ignore

// Package config — config_template.go
//
// SETUP INSTRUCTIONS
// ──────────────────────────────────────────────────────────────────────────────
//  1. Copy this file to config/config.go:
//       cp config/config_template.go config/config.go
//  2. Replace every YOUR_* placeholder with your real credentials.
//  3. config/config.go is listed in .gitignore — it will never be committed.
// ──────────────────────────────────────────────────────────────────────────────
//
// All addresses and feed IDs below have been verified on-chain / via Pyth Hermes
// as of 2026-03-07.
//
// [Pyth Feed IDs] verified via https://hermes.pyth.network/v2/updates/price/latest
//   USDC/USD  eaa020c61cc479712813461ce153894a96a6c00b21ed0cfc2798d1f9a9e9c94a  OK $1.00000
//   USDT/USD  2b89b9dc8fdf9f34709a5b106b472f0f39bb6ca9ce04b0fd7f2e971688e2e53b  OK $1.00000
//   USDe/USD  6ec879b1e9963de5ee97e9c8710b742d6228252a5e2ca12d4ae81d7fe5ee8c5d  OK $0.99934
//
// [Token Mints] verified via getAccountInfo (owner=TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA)
//   USDC  EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v  OK
//   USDT  Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB  OK
//   USDe  DEkqHyPN7GMRJ5cArtQFAWefqbZb33Hyf6s5iCwjEonT  OK
//   DAI   EjmyN6qEC1Tf1JxiG1ae7UTJhUxSwk1TCWNWqxWV4J6o  OK
//   USDS  USDSwr9ApdHk5bvJKMjzff41FfuX8bSxdKcR81vTwcA   OK
//
// [DEX Program IDs] verified via getAccountInfo (executable=true)
//   Raydium CLMM v3    CAMMCzo5YL8w4VFF8KVHrK22GGUsp5VTaW7grrKgrWqK  OK
//   Orca Whirlpool     whirLbMiicVdio4qvUfM5KAg6Ct8VwpYzGff3uctyCc    OK
//   Meteora DLMM       LBUZKhRxPF3XUpBCjp4YzTKgLccjZhTSDM9YuVaPwxo   OK
//   Jupiter LimitOrder jupoNjAxXgZ4rjzxzPMP4oxduvQsQtZzyknqvzYNrNu    OK
//
// [Pool Addresses] verified via getAccountInfo (owner = DEX program)
//   Orca USDC/USDT     HJPjoWUrhoZzkNfRpHuieeFk9WcZWjwy6PBjZ81ngndJ  OK (owner=whirL...)
//   Meteora USDC/USDT  ARwi1S4DaiTG5DX7S4M4ZsrXqpMD1MrTmbu9ue2tpmEq  OK (owner=LBUZ...) TVL~$409k
//   Raydium USDC/USDT  BZtgQEyS6eXUXicYPHecYQ7PybqodXQMvkjUbP4R8mUU  OK (owner=CAMM...) TVL~$4.2M
//
// [Jito Tip Accounts] verified via getSignaturesForAddress (all 8 active)
//   Balance=0 is normal — tips are swept each slot by validators.
//
// ──────────────────────────────────────────────────────────────────────────────
package config

import "math/rand"

// ── API Keys ──────────────────────────────────────────────────────────────────

const (
	// HeliusAPIKey — get yours at https://dev.helius.xyz/
	HeliusAPIKey = "YOUR_HELIUS_API_KEY"

	// JupiterAPIKey — get yours at https://portal.jup.ag (free tier available)
	JupiterAPIKey = "YOUR_JUPITER_API_KEY"

	// SearcherPrivateKeyBase58 — base58-encoded ed25519 private key.
	// Generate: solana-keygen new --outfile searcher.json
	// WARNING: never commit a real key.
	SearcherPrivateKeyBase58 = "YOUR_SEARCHER_PRIVATE_KEY_BASE58"

	// TelegramBotToken — create via @BotFather (optional, leave empty to disable alerts)
	TelegramBotToken = ""

	// TelegramChatID — get via @userinfobot (optional)
	TelegramChatID = ""
)

// ── RPC Endpoints ─────────────────────────────────────────────────────────────

const (
	HeliusRPCMainnet = "https://mainnet.helius-rpc.com/?api-key=" + HeliusAPIKey
	HeliusWSSMainnet = "wss://mainnet.helius-rpc.com/?api-key=" + HeliusAPIKey
)

// ── Pyth Hermes ───────────────────────────────────────────────────────────────
// Pull model only (push oracle retired June 2024 on Solana).
// Docs: https://hermes.pyth.network/docs/

const (
	PythHermesBaseURL = "https://hermes.pyth.network/v2/updates/price/latest"
)

// Pyth price feed IDs (hex). Verified 2026-03-07.
const (
	PythFeedIDUSDCUSD = "0xeaa020c61cc479712813461ce153894a96a6c00b21ed0cfc2798d1f9a9e9c94a"
	PythFeedIDUSDTUSD = "0x2b89b9dc8fdf9f34709a5b106b472f0f39bb6ca9ce04b0fd7f2e971688e2e53b"
	PythFeedIDUSDEUSD = "0x6ec879b1e9963de5ee97e9c8710b742d6228252a5e2ca12d4ae81d7fe5ee8c5d"
)

// ── Jito Bundle Engine ────────────────────────────────────────────────────────
// Source: https://github.com/jito-labs/mev-protos/blob/master/json_rpc/http.md

const (
	// JitoBundleEndpoint is the global mainnet block engine.
	// For lower latency, prefer a regional endpoint close to your server:
	//   Tokyo:       https://tokyo.mainnet.block-engine.jito.wtf/api/v1/bundles
	//   Singapore:   https://singapore.mainnet.block-engine.jito.wtf/api/v1/bundles
	//   NY:          https://ny.mainnet.block-engine.jito.wtf/api/v1/bundles
	//   Frankfurt:   https://frankfurt.mainnet.block-engine.jito.wtf/api/v1/bundles
	//   Amsterdam:   https://amsterdam.mainnet.block-engine.jito.wtf/api/v1/bundles
	JitoBundleEndpoint = "https://mainnet.block-engine.jito.wtf/api/v1/bundles"
)

// JitoTipAccounts lists all 8 official Jito tip accounts on mainnet.
// Verified 2026-03-07 via getSignaturesForAddress — all active.
// Balance=0 is normal; tips are swept each slot.
var JitoTipAccounts = [8]string{
	"9n3d1K5YD2vECAbRFhFFGYNNjiXtHXJWn9F31t89vsAV",
	"aTtUk2DHgLhKZRDjePq6eiHRKC1XXFMBiSUfQ2JNDbN",
	"B1mrQSpdeMU9gCvkJ6VsXVVoYjRGkNA7TtjMyqxrhecH",
	"9ttgPBBhRYFuQccdR1DSnb7hydsWANoDsV3P9kaGMCEh",
	"4xgEmT58RwTNsF5xm2RMYCnR1EVukdK8a1i2qFjnJFu3",
	"EoW3SUQap7ZeynXQ2QJ847aerhxbPVr843uMeTfc9dxM",
	"E2eSqe33tuhAHKTrwky5uEjaVqnb2T9ns6nHHUrN8588",
	"ARTtviJkLLt6cHGQDydfo1Wyk6M4VGZdKZ2ZhdnJL336",
}

// RandomJitoTipAccount returns a randomly selected Jito tip account address.
// Distributing tips across all 8 accounts reduces write-lock contention.
func RandomJitoTipAccount() string {
	return JitoTipAccounts[rand.Intn(len(JitoTipAccounts))]
}

// ── Stablecoin Token Mints ────────────────────────────────────────────────────
// Verified 2026-03-07 via getAccountInfo (owner=TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA).

const (
	MintUSDC = "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v"
	MintUSDT = "Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB"
	MintUSDe = "DEkqHyPN7GMRJ5cArtQFAWefqbZb33Hyf6s5iCwjEonT"
	MintDAI  = "EjmyN6qEC1Tf1JxiG1ae7UTJhUxSwk1TCWNWqxWV4J6o"
	MintUSDS = "USDSwr9ApdHk5bvJKMjzff41FfuX8bSxdKcR81vTwcA"
)

// ── DEX Program IDs ───────────────────────────────────────────────────────────
// Verified 2026-03-07 via getAccountInfo (executable=true).

const (
	RaydiumCLMMProgramID      = "CAMMCzo5YL8w4VFF8KVHrK22GGUsp5VTaW7grrKgrWqK"
	OrcaWhirlpoolProgramID    = "whirLbMiicVdio4qvUfM5KAg6Ct8VwpYzGff3uctyCc"
	MeteoraDLMMProgramID      = "LBUZKhRxPF3XUpBCjp4YzTKgLccjZhTSDM9YuVaPwxo"
	JupiterLimitOrderProgramID = "jupoNjAxXgZ4rjzxzPMP4oxduvQsQtZzyknqvzYNrNu"
	JupiterSwapBaseURL        = "https://api.jup.ag/swap/v1"
)

// ── Monitored Pool Addresses ──────────────────────────────────────────────────
// Verified 2026-03-07 via getAccountInfo (owner = DEX program).

const (
	// Orca Whirlpool USDC/USDT — owner=whirLbMiicVdio4qvUfM5KAg6Ct8VwpYzGff3uctyCc, TVL~$1.2M, tickSpacing=1
	PoolOrcaUSDCUSDT = "4fuUiYxTQ6QCrdSq9ouBYcTM7bqSwYTSyLueGZLTy4T4"

	// Meteora DLMM USDC/USDT — owner=LBUZKhRxPF3XUpBCjp4YzTKgLccjZhTSDM9YuVaPwxo, TVL~$409k
	PoolMeteoraDLMMUSDCUSDT = "ARwi1S4DaiTG5DX7S4M4ZsrXqpMD1MrTmbu9ue2tpmEq"

	// Raydium CLMM USDC/USDT — owner=CAMMCzo5YL8w4VFF8KVHrK22GGUsp5VTaW7grrKgrWqK, TVL~$4.2M
	PoolRaydiumCLMMUSDCUSDT = "BZtgQEyS6eXUXicYPHecYQ7PybqodXQMvkjUbP4R8mUU"
)

// ── Searcher Tuning ───────────────────────────────────────────────────────────

const (
	MinProfitUSD      = 0.50    // minimum net profit to execute a trade (USD)
	MaxSingleTradeUSD = 5000.0  // maximum single trade size (USD)
	DailyLossLimitUSD = 200.0   // circuit breaker daily loss limit (USD)
	DefaultTipRatio   = 0.35    // initial Jito tip as fraction of gross profit
	MinTipLamports    = 1_000   // absolute minimum Jito tip
)

// ── HTTP Configuration ────────────────────────────────────────────────────────

const (
	RPCRequestTimeoutSeconds = 10
	MaxRetries               = 3
)
