package modes

// PointerTolerance mirrors Swift Safety.swift. Standard is the default and is
// always used in Background mode; Drive and Dry-run use the chosen tolerance.
type PointerTolerance string

const (
	ToleranceSensitive PointerTolerance = "sensitive"
	ToleranceStandard  PointerTolerance = "standard"
	ToleranceAssistive PointerTolerance = "assistive"
)

func (p PointerTolerance) Valid() bool {
	return p == ToleranceSensitive || p == ToleranceStandard || p == ToleranceAssistive
}
func (p PointerTolerance) MoveThreshold() int {
	if p == ToleranceSensitive {
		return 2
	}
	return 3
}
func (p PointerTolerance) MoveWindow() float64 {
	if p == ToleranceAssistive {
		return 0.5
	}
	return 0.25
}
func (p PointerTolerance) MinTravel() float64 {
	if p == ToleranceAssistive {
		return 48
	}
	return 0
}
func (p PointerTolerance) Effective(forMode Mode) PointerTolerance {
	if forMode == Background {
		return ToleranceStandard
	}
	if !p.Valid() {
		return ToleranceStandard
	}
	return p
}
