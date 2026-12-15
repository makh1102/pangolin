package domain

import "testing"

func TestValidProviderModel(t *testing.T) {
	tests := []struct {
		provider string
		model    string
		valid    bool
	}{
		{ProviderOpenAI, "gpt-4o-transcribe", true},
		{ProviderOpenAI, "whisper-1", true},
		{ProviderOpenAI, DefaultModel, true},
		{ProviderOpenAI, AssemblyModelUniversal2, false},
		{ProviderAssemblyAI, AssemblyModelUniversal2, true},
		{ProviderAssemblyAI, AssemblyModelUniversal35ProDiarized, true},
		{ProviderAssemblyAI, "whisper-1", false},
		{ProviderLocal, LocalModel, true},
		{ProviderLocal, "whisper-1", false},
		{"unknown", "whisper-1", false},
	}
	for _, test := range tests {
		t.Run(test.provider+"/"+test.model, func(t *testing.T) {
			if got := ValidProviderModel(test.provider, test.model); got != test.valid {
				t.Fatalf("ValidProviderModel(%q, %q) = %t, want %t", test.provider, test.model, got, test.valid)
			}
		})
	}
}

func TestDefaultSettings(t *testing.T) {
	settings := DefaultSettings()
	if settings.Provider != ProviderOpenAI || settings.Model != DefaultModel {
		t.Fatalf("DefaultSettings() = %#v", settings)
	}
}
