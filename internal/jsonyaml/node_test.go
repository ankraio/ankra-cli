package jsonyaml

import "testing"

func TestNodeRejectsIncompleteOrTrailingJSON(t *testing.T) {
	for _, input := range []string{"", `{"k":`, `[true,`, `{} []`, `1 garbage`} {
		if _, err := Node([]byte(input)); err == nil {
			t.Errorf("accepted %q as one JSON document", input)
		}
	}
}
