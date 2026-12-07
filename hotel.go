package clarify

import "strconv"

// Hotel slot names in the mandated declaration order.
const (
	SlotCity     = "city"
	SlotNights   = "nights"
	SlotGuests   = "guests"
	SlotExtraBed = "extra_bed"
	SlotContact  = "contact"
)

// HotelCities are the only accepted city literals, judged literally.
var HotelCities = []string{"北京", "上海", "广州"}

// HotelSlots returns the acceptance task definition: hotel booking with the
// ordered slots city, nights, guests, extra_bed, contact.
//
//   - city:      exactly 北京 / 上海 / 广州
//   - nights:    strict integer literal in [1, 14]
//   - guests:    strict integer literal in [1, 4]
//   - extra_bed: exactly "true" / "false"; required only when guests has a
//     stored value and that value is >= 3
//   - contact:   exactly 11 ASCII half-width digits
func HotelSlots() []Slot {
	return []Slot{
		{
			Name:  SlotCity,
			Valid: Enum(HotelCities...),
		},
		{
			Name:  SlotNights,
			Valid: IntRange(1, 14),
		},
		{
			Name:  SlotGuests,
			Valid: IntRange(1, 4),
		},
		{
			Name:  SlotExtraBed,
			Valid: BoolLiteral,
			Required: func(values map[string]string) bool {
				raw, ok := values[SlotGuests]
				if !ok {
					return false
				}
				// Only validated guests literals are ever stored, but parse
				// defensively: an unparsable value means "not enough guests".
				n, err := strconv.Atoi(raw)
				if err != nil {
					return false
				}
				return n >= 3
			},
		},
		{
			Name:  SlotContact,
			Valid: DigitsExactly(11),
		},
	}
}

// Option customizes a hotel session configuration.
type Option func(*Config)

// WithMaxAsksPerSlot sets the maximum ask count per slot (default 3).
func WithMaxAsksPerSlot(n int) Option {
	return func(c *Config) { c.MaxAsksPerSlot = n }
}

// WithMaxTurns sets the maximum number of Turn calls (default 8).
func WithMaxTurns(n int) Option {
	return func(c *Config) { c.MaxTurns = n }
}

// NewHotel builds an Engine for the hotel booking task with the given
// extractor and optional budget overrides.
//
//	eng, err := clarify.NewHotel(scriptedExtractor)
//	eng, err := clarify.NewHotel(ext, clarify.WithMaxAsksPerSlot(1), clarify.WithMaxTurns(1))
func NewHotel(extractor Extractor, opts ...Option) (*Engine, error) {
	cfg := Config{
		MaxAsksPerSlot: DefaultMaxAsksPerSlot,
		MaxTurns:       DefaultMaxTurns,
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	return New(HotelSlots(), extractor, cfg)
}
