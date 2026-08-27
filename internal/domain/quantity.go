package domain

// Unit names the integer scale used by a physical quantity.
type Unit string

const (
	UnitPascal       Unit = "Pa"
	UnitMilliCelsius Unit = "mC"
	UnitMilliPercent Unit = "mPercent"
	UnitPPM          Unit = "ppm"
	UnitPumpState    Unit = "boolean"
	UnitMilliPH      Unit = "mPH"
)

// Quantity keeps process values integer-scaled; floating point is deliberately absent.
type Quantity struct {
	Value int64 `json:"value"`
	Unit  Unit  `json:"unit"`
}

// Range is an inclusive interval in one unit.
type Range struct {
	Min  int64 `json:"min"`
	Max  int64 `json:"max"`
	Unit Unit  `json:"unit"`
}

// Validate checks that the interval is ordered and names a unit.
func (r Range) Validate(field string) error {
	if r.Unit == "" {
		return NewError(CodeValidation, field+".unit", "unit is required")
	}
	if r.Min > r.Max {
		return NewError(CodeValidation, field, "minimum exceeds maximum")
	}
	return nil
}

// Contains applies the closed-interval rule used by interlocks and retests.
func (r Range) Contains(q Quantity) bool {
	return q.Unit == r.Unit && q.Value >= r.Min && q.Value <= r.Max
}

// ContainsValue checks an already unit-normalized integer.
func (r Range) ContainsValue(value int64) bool {
	return value >= r.Min && value <= r.Max
}
