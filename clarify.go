// Package clarify implements a stateful clarification-dialogue engine for
// ordered slot-filling tasks.
//
// The package is intentionally small and depends only on the Go standard
// library. Understanding user utterances is out of scope: callers supply an
// Extractor that turns one utterance into a map of slot names to raw
// original texts plus a cancel flag. Tests use scripted extractor doubles.
//
// A session is an Engine held entirely in memory. Start begins the session
// and returns the first question (the first missing required slot, ask
// number 1). Each user utterance is fed to Turn exactly once; Turn returns
// one Reply whose Kind is one of ask, done, cancelled or abandoned.
//
// Every Engine method is safe for concurrent use: Turn calls are serialized
// by an internal mutex, so concurrent calls are equivalent to some total
// sequential order. Turn counting and per-slot ask counters can never be
// lost or overwritten by interleaving.
package clarify

import (
	"errors"
	"fmt"
	"sync"
)

// Kind is the kind of a Reply.
type Kind string

const (
	// KindAsk asks the caller for one missing slot. Reply.Slot names the
	// slot and Reply.AskNumber is the 1-based ordinal of the question for
	// that slot (the Start question counts as #1).
	KindAsk Kind = "ask"
	// KindDone means every currently required slot has a valid value.
	// Reply.Values holds the final raw values keyed by slot name.
	KindDone Kind = "done"
	// KindCancelled means the Extractor reported a cancel flag. All
	// collected values are discarded.
	KindCancelled Kind = "cancelled"
	// KindAbandoned means the engine gave up: either the user-turn budget
	// was exhausted (ReasonTurnLimit) or a missing slot used up its ask
	// budget (SlotExhaustedReason).
	KindAbandoned Kind = "abandoned"
)

// Abandon reasons reported in Reply.Reason.
const (
	// ReasonTurnLimit is the abandoned reason when the number of Turn calls
	// reaches Config.MaxTurns before all required slots are filled.
	ReasonTurnLimit = "turn_limit"
)

// SlotExhaustedReason builds the abandoned reason for a slot whose ask
// budget is exhausted: "slot_exhausted:<slot name>".
func SlotExhaustedReason(slotName string) string {
	return "slot_exhausted:" + slotName
}

// Sentinel errors returned by the engine.
var (
	// ErrAlreadyStarted is returned by the second and later Start calls.
	ErrAlreadyStarted = errors.New("clarify: Start called more than once")

	// ErrNotStarted is returned by Turn before Start has been called.
	ErrNotStarted = errors.New("clarify: Turn called before Start")

	// ErrAlreadyEnded is returned by Turn after the session reached a
	// terminal state (done, cancelled or abandoned).
	ErrAlreadyEnded = errors.New("clarify: Turn called after session ended")

	// ErrInvalidConfig is returned by New when the configuration or task
	// definition is unusable.
	ErrInvalidConfig = errors.New("clarify: invalid configuration")
)

// Default budgets used when a Config field is left at its zero value.
const (
	DefaultMaxAsksPerSlot = 3
	DefaultMaxTurns       = 8
)

// Config configures the asking and turn budgets of an Engine.
type Config struct {
	// MaxAsksPerSlot is the maximum number of times a single slot may be
	// asked, counting the Start question as ask #1. A zero value defaults
	// to DefaultMaxAsksPerSlot (3). Values below zero are rejected by New.
	MaxAsksPerSlot int

	// MaxTurns is the maximum number of Turn calls; Start is not counted.
	// A zero value defaults to DefaultMaxTurns (8). Values below zero are
	// rejected by New.
	MaxTurns int
}

func (c Config) normalized() (Config, error) {
	if c.MaxAsksPerSlot == 0 {
		c.MaxAsksPerSlot = DefaultMaxAsksPerSlot
	}
	if c.MaxTurns == 0 {
		c.MaxTurns = DefaultMaxTurns
	}
	if c.MaxAsksPerSlot < 1 || c.MaxTurns < 1 {
		return Config{}, fmt.Errorf("%w: MaxAsksPerSlot and MaxTurns must be >= 1, got %d and %d",
			ErrInvalidConfig, c.MaxAsksPerSlot, c.MaxTurns)
	}
	return c, nil
}

// Extraction is the result of understanding one user utterance.
type Extraction struct {
	// Values maps task slot names to the raw original text heard for that
	// slot. Names not present in the task definition are ignored and are
	// never added to the invalid list.
	Values map[string]string

	// Cancel is true when the user wants to cancel the session. When true,
	// Turn ends the session as cancelled without inspecting Values.
	Cancel bool
}

// Extractor understands a user utterance. It is supplied by the caller;
// the engine never implements speech or language understanding itself.
//
// When Extract returns a non-nil error, Turn returns that same error
// unchanged: the turn is not counted, and stored values and ask counters
// are left untouched.
type Extractor interface {
	Extract(utterance string) (Extraction, error)
}

// Reply is the result of Start or Turn.
type Reply struct {
	// Kind is one of KindAsk, KindDone, KindCancelled, KindAbandoned.
	Kind Kind

	// Slot is the asked slot name for KindAsk; empty otherwise.
	Slot string

	// AskNumber is the 1-based ordinal of the question for Slot when
	// Kind is KindAsk. The Start question is AskNumber 1.
	AskNumber int

	// Values holds a copy of the final accepted raw values for KindDone.
	// Only currently required slots with values are present; a slot that
	// became unrequired (for example extra_bed when guests drops below 3)
	// is deleted and therefore absent.
	Values map[string]string

	// Reason carries the abandoned reason for KindAbandoned:
	// ReasonTurnLimit or SlotExhaustedReason(Slot).
	Reason string

	// Invalid is the slot names whose raw values were rejected on this
	// Turn, in slot declaration order. It is always a non-nil slice in
	// replies produced by Start/Turn success paths; it is empty for Start
	// and cancelled replies and for turns with no rejected value.
	Invalid []string
}

type sessionState int

const (
	stateNew sessionState = iota
	stateRunning
	stateEnded
)

// Engine is one in-memory clarification session for a fixed ordered task
// definition. A zero Engine is not usable; create one with New.
type Engine struct {
	mu sync.Mutex

	slots []Slot
	ext   Extractor
	cfg   Config

	state sessionState

	// turns is the number of successfully extracted Turn calls processed.
	// Start is not counted; extractor errors and pre-start/post-end calls
	// do not increment it.
	turns int

	// values holds the currently accepted raw text per slot name.
	values map[string]string

	// asks holds the number of questions delivered so far per slot,
	// including the Start question. Reset to 0 when a slot becomes
	// unrequired.
	asks map[string]int
}

// New creates an Engine for the given ordered slots, extractor and config.
// The slots slice is copied; the extractor must be non-nil and every slot
// must have a unique non-empty name and a non-nil Valid rule.
func New(slots []Slot, extractor Extractor, cfg Config) (*Engine, error) {
	normalized, err := cfg.normalized()
	if err != nil {
		return nil, err
	}
	if extractor == nil {
		return nil, fmt.Errorf("%w: nil Extractor", ErrInvalidConfig)
	}

	copied := make([]Slot, len(slots))
	names := make(map[string]struct{}, len(slots))
	for i, slot := range slots {
		if slot.Name == "" {
			return nil, fmt.Errorf("%w: slot at index %d has an empty name", ErrInvalidConfig, i)
		}
		if _, dup := names[slot.Name]; dup {
			return nil, fmt.Errorf("%w: duplicate slot name %q", ErrInvalidConfig, slot.Name)
		}
		if slot.Valid == nil {
			return nil, fmt.Errorf("%w: slot %q has no Valid rule", ErrInvalidConfig, slot.Name)
		}
		names[slot.Name] = struct{}{}
		copied[i] = slot
	}

	return &Engine{
		slots:  copied,
		ext:    extractor,
		cfg:    normalized,
		state:  stateNew,
		values: make(map[string]string),
		asks:   make(map[string]int),
	}, nil
}

// Start begins the session. It returns the first ask for the first missing
// required slot (ask number 1). Start must be called exactly once: a
// second call returns ErrAlreadyStarted. Start does not count as a Turn.
func (e *Engine) Start() (Reply, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.state != stateNew {
		return Reply{}, ErrAlreadyStarted
	}
	e.state = stateRunning
	return e.decide(nil), nil
}

// Turn feeds one user utterance to the session.
//
// The full transition (extraction, validation, state updates and reply
// decision) runs under the engine mutex, so concurrent Turn calls are
// serialized and their combined effect is equivalent to some sequential
// ordering.
func (e *Engine) Turn(utterance string) (Reply, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.state == stateNew {
		return Reply{}, ErrNotStarted
	}
	if e.state == stateEnded {
		return Reply{}, ErrAlreadyEnded
	}

	extraction, err := e.ext.Extract(utterance)
	if err != nil {
		// Return the caller's error exactly; no state changes.
		return Reply{}, err
	}

	e.turns++

	if extraction.Cancel {
		// Cancellation wins immediately: discard every collected value
		// and ignore all slots carried by this same extraction.
		e.values = make(map[string]string)
		e.asks = make(map[string]int)
		e.state = stateEnded
		return Reply{Kind: KindCancelled, Invalid: []string{}}, nil
	}

	invalid := make([]string, 0)

	// Process the extraction in slot declaration order. Map iteration order
	// is deliberately not used: requirement checks and acceptance of slots
	// later in the order can depend on values stored by earlier slots in
	// this same turn (e.g. guests=3 before extra_bed).
	for _, slot := range e.slots {
		raw, present := extraction.Values[slot.Name]
		if !present {
			continue
		}
		if !e.slotRequired(slot) {
			// Currently not required: the raw value is ignored entirely
			// (and is not judged as invalid).
			continue
		}
		if slot.Valid(raw) {
			// Valid: store the literal as-is, overwriting any old value.
			e.values[slot.Name] = raw
		} else {
			// Invalid: keep the old value untouched and record the slot.
			invalid = append(invalid, slot.Name)
		}
	}

	// After the turn, any slot that became unrequired loses its stored
	// value (if any) and its ask counter is reset to zero, so when it
	// becomes required again its next question is ask #1.
	for _, slot := range e.slots {
		if !e.slotRequired(slot) {
			delete(e.values, slot.Name)
			e.asks[slot.Name] = 0
		}
	}

	return e.decide(invalid), nil
}

// slotRequired reports whether slot is required against the current
// stored values. Caller holds e.mu.
func (e *Engine) slotRequired(slot Slot) bool {
	if slot.Required == nil {
		return true
	}
	return slot.Required(e.values)
}

// allRequiredFilled reports whether every currently required slot has a
// stored value. Caller holds e.mu.
func (e *Engine) allRequiredFilled() bool {
	for _, slot := range e.slots {
		if e.slotRequired(slot) {
			if _, ok := e.values[slot.Name]; !ok {
				return false
			}
		}
	}
	return true
}

// decide applies the reply priority after a Start or a processed Turn:
//
//  1. all required slots filled            -> done (even on the last turn)
//  2. turn budget reached                 -> abandoned / turn_limit
//  3. first missing required slot whose
//     ask budget is exhausted             -> abandoned / slot_exhausted:<name>
//  4. otherwise increment that slot's ask
//     counter and reply ask with the new ordinal.
//
// The invalid list is attached to every non-cancellation reply produced by
// a Turn; Start passes nil and gets an empty slice.
//
// Caller holds e.mu.
func (e *Engine) decide(invalid []string) Reply {
	if invalid == nil {
		invalid = []string{}
	}

	if e.allRequiredFilled() {
		e.state = stateEnded
		return Reply{
			Kind:    KindDone,
			Values:  e.snapshotValues(),
			Invalid: invalid,
		}
	}

	if e.turns >= e.cfg.MaxTurns {
		e.state = stateEnded
		return Reply{
			Kind:    KindAbandoned,
			Reason:  ReasonTurnLimit,
			Invalid: invalid,
		}
	}

	for _, slot := range e.slots {
		if !e.slotRequired(slot) {
			continue
		}
		if _, filled := e.values[slot.Name]; filled {
			continue
		}

		asked := e.asks[slot.Name]
		if asked >= e.cfg.MaxAsksPerSlot {
			e.state = stateEnded
			return Reply{
				Kind:    KindAbandoned,
				Slot:    slot.Name,
				Reason:  SlotExhaustedReason(slot.Name),
				Invalid: invalid,
			}
		}

		next := asked + 1
		e.asks[slot.Name] = next
		return Reply{
			Kind:      KindAsk,
			Slot:      slot.Name,
			AskNumber: next,
			Invalid:   invalid,
		}
	}

	// The loop above exits only when every required slot is filled, which
	// contradicts allRequiredFilled being false; unreachable in practice.
	e.state = stateEnded
	return Reply{Kind: KindAbandoned, Reason: ReasonTurnLimit, Invalid: invalid}
}

// snapshotValues returns a copy of the current values map so callers can
// not mutate engine state through a done Reply. Caller holds e.mu.
func (e *Engine) snapshotValues() map[string]string {
	out := make(map[string]string, len(e.values))
	for name, raw := range e.values {
		out[name] = raw
	}
	return out
}
