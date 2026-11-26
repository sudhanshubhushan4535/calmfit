package progression

import "strconv"

// kg formats grams as kilograms without trailing zeros: 2500 -> "2.5", 5000 -> "5".
func kg(grams int) string {
	return strconv.FormatFloat(float64(grams)/1000, 'f', -1, 64)
}
