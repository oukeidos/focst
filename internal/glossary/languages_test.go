package glossary

import "testing"

func TestCheckLanguages(t *testing.T) {
	for _, version := range []string{CloudPromptVersion, PromptVersion} {
		a := Artifact{Version: 1, PromptVersion: version, SourceLang: "iw", TargetLang: "pt_br"}
		if err := a.CheckLanguages("he", "pt-BR"); err != nil {
			t.Fatal(err)
		}
		for _, pair := range [][2]string{{"he", "pt"}, {"pt-BR", "he"}, {"he", "pt-PT"}, {"he", "pt-XX"}} {
			if err := a.CheckLanguages(pair[0], pair[1]); err == nil {
				t.Errorf("accepted %s %v", version, pair)
			}
		}
		a.SourceLang, a.TargetLang = "", ""
		if err := a.CheckLanguages("he", "pt"); (err == nil) != (version == PromptVersion) {
			t.Fatal(version, err)
		}
	}
}
