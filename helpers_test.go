package clarify_test

import (
	"sync"

	"clarify"
)

// scriptedExtractor is the scripted Extractor double used by the tests:
// each utterance key returns a fixed Extraction, or a fixed error. Utterances
// not programmed return an empty Extraction (no slots, no cancel).
type scriptedExtractor struct {
	mu    sync.Mutex
	game  map[string]clarify.Extraction
	errs  map[string]error
	calls []string
}

func newScriptedExtractor() *scriptedExtractor {
	return &scriptedExtractor{
		game: map[string]clarify.Extraction{},
		errs: map[string]error{},
	}
}

// set programs the fixed extraction returned for utterance.
func (s *scriptedExtractor) set(utterance string, ex clarify.Extraction) *scriptedExtractor {
	s.game[utterance] = ex
	return s
}

// fail programs the fixed error returned for utterance.
func (s *scriptedExtractor) fail(utterance string, err error) *scriptedExtractor {
	s.errs[utterance] = err
	return s
}

func (s *scriptedExtractor) Extract(utterance string) (clarify.Extraction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, utterance)
	if err, ok := s.errs[utterance]; ok {
		return clarify.Extraction{}, err
	}
	if ex, ok := s.game[utterance]; ok {
		return ex, nil
	}
	return clarify.Extraction{}, nil
}

func (s *scriptedExtractor) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

// fixedExtractor returns the same extraction (and optional error) for every
// utterance. Used by concurrency tests.
type fixedExtractor struct {
	ex  clarify.Extraction
	err error
}

func (f fixedExtractor) Extract(string) (clarify.Extraction, error) {
	return f.ex, f.err
}

func extOf(values map[string]string) clarify.Extraction {
	return clarify.Extraction{Values: values}
}

func cancelExt(values map[string]string) clarify.Extraction {
	return clarify.Extraction{Values: values, Cancel: true}
}
