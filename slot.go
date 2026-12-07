package clarify

import "strconv"

// Slot describes one ordered slot of a task definition.
//
// Slots are processed strictly in declaration order. A slot may be
// conditionally required: Required is evaluated against the raw values
// currently stored (which includes values accepted earlier in the same
// Turn, because processing follows declaration order).
type Slot struct {
	// Name is the unique slot identifier. It is the key used in
	// Extraction.Values and in Reply.Slot.
	Name string

	// Valid decides whether a raw original text is an acceptable value.
	// Implementations must judge the raw text literally: the engine never
	// trims whitespace, changes case, or normalizes full-width characters.
	Valid func(raw string) bool

	// Required reports whether the slot is needed at this moment, given the
	// stored raw values of all slots. A nil function means the slot is
	// always required.
	Required func(values map[string]string) bool
}

// Enum returns a Valid rule that accepts only exactly one of the given
// literals. Matching is literal and case-sensitive, so "True" does not
// match "true" and surrounding spaces make a value invalid.
func Enum(literals ...string) func(raw string) bool {
	allowed := make(map[string]struct{}, len(literals))
	for _, literal := range literals {
		allowed[literal] = struct{}{}
	}
	return func(raw string) bool {
		_, ok := allowed[raw]
		return ok
	}
}

// IsStrictDecimal reports whether s follows the task's integer literal
// grammar: the single digit "0", or a non-empty run of ASCII digits whose
// first byte is not '0'. There is no sign and no whitespace. Full-width
// digits are multi-byte UTF-8 and fail the ASCII digit check.
func IsStrictDecimal(s string) bool {
	if s == "0" {
		return true
	}
	if s == "" || s[0] == '0' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// IntRange returns a Valid rule for strict integer literals whose parsed
// value lies in [min, max] (inclusive).
//
// The grammar is the literal one required by the task: "0" or a digit
// string not starting with '0'; no sign, no spaces, no decimal point.
// Thus "03", "+3", "-1", " 3", "14.0", "00" and the full-width "１" are
// all rejected. A literal "0" passes the grammar but fails any range with
// min > 0. Over-long digit strings that overflow int are rejected.
func IntRange(min, max int) func(raw string) bool {
	return func(raw string) bool {
		if !IsStrictDecimal(raw) {
			return false
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return false
		}
		return n >= min && n <= max
	}
}

// BoolLiteral is the Valid rule for the literal booleans "true" and
// "false" only. "True", "FALSE", " true" and "1" are invalid.
func BoolLiteral(raw string) bool {
	return raw == "true" || raw == "false"
}

// DigitsExactly returns a Valid rule accepting exactly n ASCII half-width
// digits. The byte length must equal n and every byte must be in '0'..'9',
// so full-width digits, digit strings of the wrong length and strings
// containing spaces are all rejected.
func DigitsExactly(n int) func(raw string) bool {
	return func(raw string) bool {
		if len(raw) != n {
			return false
		}
		for i := 0; i < len(raw); i++ {
			if raw[i] < '0' || raw[i] > '9' {
				return false
			}
		}
		return true
	}
}
