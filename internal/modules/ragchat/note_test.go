package ragchat

import "testing"

func TestNoteVisibility(t *testing.T) {
	cases := map[string]string{
		"":            NoteVisibilityTeam,
		"team":        NoteVisibilityTeam,
		"private":     NoteVisibilityPrivate,
		"PRIVATE":     NoteVisibilityPrivate,
		"  Private  ": NoteVisibilityPrivate,
		"weird":       NoteVisibilityTeam, // 非法值一律按团队可见，避免误收窄
	}
	for in, want := range cases {
		if got := noteVisibility(in); got != want {
			t.Errorf("noteVisibility(%q) = %q, want %q", in, got, want)
		}
	}
}
