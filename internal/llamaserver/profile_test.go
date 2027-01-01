package llamaserver

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/oukeidos/focst/internal/userconfig"
)

func TestLegacyRepairOverride(t *testing.T) {
	var profiles Profiles
	if err := json.Unmarshal([]byte(`{
		"a":{"Launch":{"MTP":true,"ExtraArgs":["-ncffn","23"]},"Concurrency":1,"MaxTokens":7000,"StayLoaded":true,"RepairResidue":true},
		"b":{"RepairResidue":false},
		"c":{"RepairResidue":true,"Overrides":{"Cleanup":"off","AutoGlossary":false,"ContextSize":0}}
	}`), &profiles); err != nil {
		t.Fatal(err)
	}
	a := profiles["a"]
	if a.Overrides.Cleanup != userconfig.CleanupRepair || !a.Launch.MTP || !a.StayLoaded || a.MaxTokens != 7000 || a.Concurrency != 1 || !reflect.DeepEqual(a.Launch.ExtraArgs, []string{"-ncffn", "23"}) {
		t.Fatal(a)
	}
	if profiles["b"].Overrides != (userconfig.TranslationOverrides{}) {
		t.Fatal("legacy false must inherit")
	}
	c := profiles["c"].Overrides
	if c.Cleanup != userconfig.CleanupOff || c.AutoGlossary != userconfig.Explicit(false) || c.ContextSize != userconfig.Explicit(0) {
		t.Fatal(c)
	}
	raw, err := json.Marshal(profiles)
	if err != nil || strings.Contains(string(raw), "RepairResidue") || strings.Count(string(raw), `"Overrides"`) != 2 || !strings.Contains(string(raw), `"Overrides":{"Cleanup":"repair"}`) {
		t.Fatal(string(raw), err)
	}
	var roundtrip Profiles
	if err := json.Unmarshal(raw, &roundtrip); err != nil || !reflect.DeepEqual(profiles, roundtrip) {
		t.Fatal("round trip", err)
	}
}
