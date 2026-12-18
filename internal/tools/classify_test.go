package tools

import "testing"

func TestClassifySafeCommands(t *testing.T) {
	safe := []string{
		"ls -la",
		"go build ./...",
		"cat README.md",
		"echo hello > out.txt",
		"grep -r foo src/",
		"mkdir -p tmp/x",
	}
	for _, c := range safe {
		if ClassifyCommand(c) != Safe {
			t.Errorf("команда %q должна быть безопасной", c)
		}
	}
}

func TestClassifyDangerousCommands(t *testing.T) {
	dangerous := []string{
		"ls ..",
		"cat /etc/passwd",
		"cd /tmp && ls",
		"sudo rm file",
		"rm -rf /",
		"curl https://example.com",
		"echo x > /tmp/x",
		"dd if=/dev/zero of=disk",
	}
	for _, c := range dangerous {
		if ClassifyCommand(c) != Dangerous {
			t.Errorf("команда %q должна требовать подтверждения", c)
		}
	}
}

func TestClassifyToolCall(t *testing.T) {
	if ClassifyToolCall("read_file", `{"path":"a.txt"}`) != Safe {
		t.Error("read_file должен быть безопасным")
	}
	if ClassifyToolCall("run_command", `{"command":"ls"}`) != Safe {
		t.Error("ls должен быть безопасным")
	}
	if ClassifyToolCall("run_command", `{"command":"ls /etc"}`) != Dangerous {
		t.Error("ls /etc должен требовать подтверждения")
	}
	if ClassifyToolCall("run_command", `not json`) != Dangerous {
		t.Error("невалидный JSON должен требовать подтверждения")
	}
}
