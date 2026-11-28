package book

// Keep the panel's whole-percent truncation rule in every generated coverage label.
func recipeCoveragePercent(coverage float64, fullyVerified bool) int {
	percent := int(coverage * 100)
	if !fullyVerified && percent >= 100 {
		return 99
	}
	return percent
}
