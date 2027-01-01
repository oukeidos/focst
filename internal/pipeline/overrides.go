package pipeline

import (
	"time"

	"github.com/oukeidos/focst/internal/userconfig"
)

// ApplyPresetOverrides merges a named preset into the caller's defaults.
// Resolve once when starting a translation. Resume uses the recorded values.
func (c *Config) ApplyPresetOverrides() {
	o := c.PresetOverrides
	c.AutoGlossary = o.AutoGlossary.Or(c.AutoGlossary)
	c.ChunkSize = o.ChunkSize.Or(c.ChunkSize)
	c.ContextSize = o.ContextSize.Or(c.ContextSize)
	c.SentenceAwareChunks = o.SentenceAware.Or(c.SentenceAwareChunks)
	c.MinChunkSize = o.MinChunkSize.Or(c.MinChunkSize)
	c.MaxChunkSize = o.MaxChunkSize.Or(c.MaxChunkSize)
	c.TranslationRetryAttempts = o.Attempts.Or(c.TranslationRetryAttempts)
	if o.TimeoutSeconds.Set {
		c.TranslationTimeout = time.Duration(o.TimeoutSeconds.Value) * time.Second
	}
	c.NoPreprocess = !o.Preprocess.Or(!c.NoPreprocess)
	c.NoPostprocess = !o.Postprocess.Or(!c.NoPostprocess)
	c.NoLangPreprocess = !o.LangPreprocess.Or(!c.NoLangPreprocess)
	c.NoLangPostprocess = !o.LangPostprocess.Or(!c.NoLangPostprocess)
	switch o.Cleanup {
	case userconfig.CleanupOff:
		c.DetectResidue, c.RepairResidue = false, false
	case userconfig.CleanupDetect:
		c.DetectResidue, c.RepairResidue = true, false
	case userconfig.CleanupRepair:
		c.DetectResidue, c.RepairResidue = true, true
	}
}
