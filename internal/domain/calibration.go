package domain

import "math/big"

// RoundingMode makes integer calibration behavior explicit and reproducible.
type RoundingMode string

const (
	RoundTowardZero RoundingMode = "toward_zero"
	RoundHalfAway   RoundingMode = "half_away_from_zero"
)

// Calibration converts a raw device integer into a normalized process quantity.
type Calibration struct {
	Source      Source       `json:"source"`
	Version     string       `json:"version"`
	Numerator   int64        `json:"numerator"`
	Denominator int64        `json:"denominator"`
	Offset      int64        `json:"offset"`
	InputMin    int64        `json:"input_min"`
	InputMax    int64        `json:"input_max"`
	Unit        Unit         `json:"unit"`
	Rounding    RoundingMode `json:"rounding"`
	Enabled     bool         `json:"enabled"`
}

// Validate rejects disabled and incomplete calibration versions before a batch freezes them.
func (c Calibration) Validate() error {
	if c.Source == "" || c.Version == "" || c.Unit == "" {
		return NewError(CodeValidation, "calibration", "source, version, and unit are required")
	}
	if !c.Enabled {
		return NewError(CodeValidation, "calibration.enabled", "calibration is disabled")
	}
	if c.Denominator <= 0 {
		return NewError(CodeValidation, "calibration.denominator", "denominator must be positive")
	}
	if c.InputMin > c.InputMax {
		return NewError(CodeValidation, "calibration.input", "input range is invalid")
	}
	if c.Rounding != RoundTowardZero && c.Rounding != RoundHalfAway {
		return NewError(CodeValidation, "calibration.rounding", "unsupported rounding mode")
	}
	return nil
}

// Apply performs checked multiply, divide, rounding, and offset addition.
func (c Calibration) Apply(raw int64) (Quantity, error) {
	if err := c.Validate(); err != nil {
		return Quantity{}, err
	}
	if raw < c.InputMin || raw > c.InputMax {
		return Quantity{}, NewError(CodeOutOfRange, "raw_value", "raw value is outside calibration input range")
	}

	product := new(big.Int).Mul(big.NewInt(raw), big.NewInt(c.Numerator))
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(product, big.NewInt(c.Denominator), remainder)
	if c.Rounding == RoundHalfAway && remainder.Sign() != 0 {
		twiceRemainder := new(big.Int).Lsh(new(big.Int).Abs(remainder), 1)
		if twiceRemainder.Cmp(big.NewInt(c.Denominator)) >= 0 {
			if product.Sign() > 0 {
				quotient.Add(quotient, big.NewInt(1))
			} else {
				quotient.Sub(quotient, big.NewInt(1))
			}
		}
	}
	quotient.Add(quotient, big.NewInt(c.Offset))
	if !quotient.IsInt64() {
		return Quantity{}, NewError(CodeOverflow, "raw_value", "calibration result exceeds int64")
	}
	return Quantity{Value: quotient.Int64(), Unit: c.Unit}, nil
}
