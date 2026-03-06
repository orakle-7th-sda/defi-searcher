// Package detector — stable_registry.go
// Defines the stablecoin trust registry with pre-assigned risk grades.
// Grades determine the maximum capital exposure allowed per stablecoin.
//
// Grades are set at system startup and cannot change at runtime.
// GradeX assets are blocked entirely from all strategies.
package detector

import "github.com/shopspring/decimal"

// Grade represents the risk classification of a stablecoin.
type Grade int

const (
	GradeS Grade = iota // USDC, USDT — 80% capital allowed
	GradeA              // DAI, USDS — 50% capital allowed
	GradeB              // USDe — 30% capital allowed
	GradeC              // USD1, PYUSD, FDUSD — 10% capital allowed
	GradeX              // Algorithmic / partial-collateral — entry forbidden
)

// String returns a human-readable grade label.
func (g Grade) String() string {
	switch g {
	case GradeS:
		return "S"
	case GradeA:
		return "A"
	case GradeB:
		return "B"
	case GradeC:
		return "C"
	case GradeX:
		return "X"
	default:
		return "?"
	}
}

// Registry holds stablecoin symbol → Grade mappings.
type Registry struct {
	grades map[string]Grade
}

// DefaultRegistry returns the pre-configured stablecoin grade registry.
// All unlisted stablecoins default to GradeX (entry forbidden).
func DefaultRegistry() *Registry {
	return &Registry{
		grades: map[string]Grade{
			// Grade S: full-reserve, regulated, large issuers
			"USDC": GradeS,
			"USDT": GradeS,
			// Grade A: over-collateralised CDP, proven structure
			"DAI":  GradeA,
			"USDS": GradeA,
			// Grade B: delta-neutral synthetic, audited
			"USDe": GradeB,
			// Grade C: new or complex structure, limited exposure
			"USD1":  GradeC,
			"PYUSD": GradeC,
			"FDUSD": GradeC,
		},
	}
}

// Grade returns the risk grade for a stablecoin symbol.
// Unknown symbols return GradeX (forbidden).
func (r *Registry) Grade(symbol string) Grade {
	if g, ok := r.grades[symbol]; ok {
		return g
	}
	return GradeX
}

// MaxExposure returns the maximum allowed capital exposure for a symbol.
// Returns zero for GradeX assets.
func (r *Registry) MaxExposure(symbol string, totalCapital decimal.Decimal) decimal.Decimal {
	ratios := map[Grade]float64{
		GradeS: 0.80,
		GradeA: 0.50,
		GradeB: 0.30,
		GradeC: 0.10,
		GradeX: 0.00,
	}
	ratio := ratios[r.Grade(symbol)]
	return totalCapital.Mul(decimal.NewFromFloat(ratio))
}

// IsAllowed returns true if the symbol can be traded (not GradeX).
func (r *Registry) IsAllowed(symbol string) bool {
	return r.Grade(symbol) != GradeX
}
