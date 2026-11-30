// AI-log: written by an agent (Claude) from the owner's design; the owner chose the package, the function and what counts as valid.

// Package luhn checks order numbers with the Luhn checksum.
package luhn

// Valid reports whether s is a non-empty string of ASCII digits whose Luhn checksum holds.
func Valid(s string) bool {
	if s == "" {
		return false
	}
	sum := 0
	// From the right, every second digit is doubled; subtracting 9 from a doubled digit over 9
	// equals adding its two digits.
	double := false
	for i := len(s) - 1; i >= 0; i-- {
		c := s[i]
		if c < '0' || c > '9' {
			return false
		}
		d := int(c - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}
