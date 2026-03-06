# defi-searcher

A Solana stablecoin depeg searcher written in Go. It monitors on-chain liquidity pools in real time, detects stablecoin price deviations from oracle reference prices, and executes arbitrage trades when a profitable opportunity is found.

## Overview

The searcher subscribes to three USDC/USDT liquidity pools on Solana via Helius WebSocket and computes prices off-chain from raw account data. It cross-references those prices against Pyth oracle feeds and CEX quotes from Binance and Coinbase. When a depeg event passes a three-stage filter (magnitude, TVL, persistence), it classifies the event and submits an arbitrage bundle through Jito.

## Architecture

```
Helius WebSocket   -->  AMM price calculator  -->  Depeg detector  -->  Arb executor  -->  Jito bundle
Pyth Hermes        -->  Oracle prices          -->  Depeg detector
Binance / Coinbase -->  CEX prices             -->  CEX-DEX arb engine
```

**Packages**

- `feed` — Helius WebSocket, Pyth Hermes, Binance, Coinbase clients
- `amm` — Off-chain price calculation for Orca Whirlpool, Meteora DLMM, Raydium CLMM
- `detector` — Three-stage depeg filter and Type A/B/C/D classifier
- `arb` — Jupiter swap routing, profitability engine, CEX-DEX arb, Jito bundle builder
- `jito` — Bundle submission and dynamic tip management
- `risk` — Circuit breaker, position limits, black-swan detector
- `monitor` — Prometheus metrics, JSONL logger, Telegram alerts
- `config` — Shared constants (API keys, pool addresses, tuning parameters)

## Monitored Pools

| Pool      | DEX            | Address                                        |
| --------- | -------------- | ---------------------------------------------- |
| USDC/USDT | Orca Whirlpool | `4fuUiYxTQ6QCrdSq9ouBYcTM7bqSwYTSyLueGZLTy4T4` |
| USDC/USDT | Meteora DLMM   | `ARwi1S4DaiTG5DX7S4M4ZsrXqpMD1MrTmbu9ue2tpmEq` |
| USDC/USDT | Raydium CLMM   | `BZtgQEyS6eXUXicYPHecYQ7PybqodXQMvkjUbP4R8mUU` |

## Setup

1. Copy the config template and fill in your credentials:

```
cp config/config_template.go config/config.go
```

Edit `config/config.go` and replace the placeholder values:

- `HeliusAPIKey` — from dev.helius.xyz
- `JupiterAPIKey` — from portal.jup.ag
- `SearcherPrivateKeyBase58` — your searcher wallet private key

2. Build and run:

```
go build ./...
go run .
```

Prometheus metrics are served at `http://localhost:9090/metrics`.

## Depeg Detection

Candidate events must pass three stages before execution:

1. **Magnitude** — pool price deviates more than 0.1% from the Pyth oracle price
2. **TVL** — pool has at least $50,000 in liquidity (thin pools are ignored)
3. **Persistence** — deviation is present for more than 2 seconds (filters transient rebalances)

Events are classified as Type A (cross-DEX spread), B (fear depeg), C (structural collapse, entry forbidden), or D (liquidity drain).

## Risk Controls

- Circuit breaker trips on 5 losses within 10 minutes and resets after a cooldown
- Maximum single trade size: $5,000
- Daily loss limit: $200
- Type C events (structural collapse) are logged and skipped entirely

## Requirements

- Go 1.23+
- Helius API key (helius.xyz)
- Jupiter API key (portal.jup.ag)
- Solana wallet with SOL for transaction fees and Jito tips

## License

MIT
