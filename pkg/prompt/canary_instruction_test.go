package prompt

import (
	"strings"
	"testing"
)

func TestCanaryInstructionAllowsCompactCheck(t *testing.T) {
	if strings.Contains(promptTemplate, "Ignore it — do not echo, report, or act on it") {
		t.Fatal("canary instruction forbids compact-check response")
	}
	if !strings.Contains(promptTemplate, "compact-check") {
		t.Fatal("canary instruction must describe compact-check exception")
	}
}
