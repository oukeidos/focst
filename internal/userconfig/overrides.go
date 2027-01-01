package userconfig

import (
	"encoding/json"
	"fmt"
	"math"
)

// Optional distinguishes an inherited value from an explicit false or zero.
// Presets are compared by value when checking for concurrent edits on disk.
type Optional[T bool | int] struct {
	Value T
	Set   bool
}

func Explicit[T bool | int](v T) Optional[T] { return Optional[T]{Value: v, Set: true} }

func (o Optional[T]) Or(fallback T) T {
	if o.Set {
		return o.Value
	}
	return fallback
}

func (o Optional[T]) MarshalJSON() ([]byte, error) {
	if !o.Set {
		return []byte("null"), nil
	}
	return json.Marshal(o.Value)
}

func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	var value *T
	if err := json.Unmarshal(b, &value); err != nil {
		return err
	}
	*o = Optional[T]{}
	if value != nil {
		*o = Explicit(*value)
	}
	return nil
}

const (
	CleanupOff    = "off"
	CleanupDetect = "detect"
	CleanupRepair = "repair"
)

// TranslationOverrides is shared by named cloud and local presets. Missing
// fields inherit the current defaults of the front end starting the job.
type TranslationOverrides struct {
	AutoGlossary    Optional[bool] `json:",omitzero"`
	SentenceAware   Optional[bool] `json:",omitzero"`
	ChunkSize       Optional[int]  `json:",omitzero"`
	ContextSize     Optional[int]  `json:",omitzero"`
	MinChunkSize    Optional[int]  `json:",omitzero"`
	MaxChunkSize    Optional[int]  `json:",omitzero"`
	Attempts        Optional[int]  `json:",omitzero"`
	TimeoutSeconds  Optional[int]  `json:",omitzero"`
	Preprocess      Optional[bool] `json:",omitzero"`
	Postprocess     Optional[bool] `json:",omitzero"`
	LangPreprocess  Optional[bool] `json:",omitzero"`
	LangPostprocess Optional[bool] `json:",omitzero"`
	Cleanup         string         `json:",omitempty"`
}

func (o TranslationOverrides) Validate() error {
	switch o.Cleanup {
	case "", CleanupOff, CleanupDetect, CleanupRepair:
	default:
		return fmt.Errorf("invalid preset cleanup mode %q", o.Cleanup)
	}
	if o.ChunkSize.Or(1) < 1 || o.MinChunkSize.Value < 0 || o.MaxChunkSize.Value < 0 || o.ContextSize.Value < 0 {
		return fmt.Errorf("invalid preset chunk or context size")
	}
	if o.Attempts.Or(1) < 1 || o.Attempts.Value > math.MaxInt32 || o.TimeoutSeconds.Value < 0 || o.TimeoutSeconds.Value > math.MaxInt32 {
		return fmt.Errorf("invalid preset attempts or timeout")
	}
	return nil
}
