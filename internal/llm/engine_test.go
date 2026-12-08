package llm

import "testing"

func TestWholeRunesHoldsBackAPartCharacter(t *testing.T) {
	euro := []byte("€") // 3 bytes
	for _, tc := range []struct {
		in   []byte
		want int
	}{
		{[]byte("abc"), 3},
		{append([]byte("ab"), euro[:1]...), 2},
		{append([]byte("ab"), euro[:2]...), 2},
		{append([]byte("ab"), euro...), 5},
		{nil, 0},
	} {
		if got := wholeRunes(tc.in); got != tc.want {
			t.Errorf("wholeRunes(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

// GORUN_LLM_CONTEXT sets the context, never below minContext; unset or unusable is the default.
func TestContextSize(t *testing.T) {
	for in, want := range map[string]int{"": defaultContext, "x": defaultContext, "-5": defaultContext, "1000": minContext, "32768": 32768} {
		t.Setenv("GORUN_LLM_CONTEXT", in)
		if got := contextSize(); got != want {
			t.Errorf("GORUN_LLM_CONTEXT=%q: %d, want %d", in, got, want)
		}
	}
}
