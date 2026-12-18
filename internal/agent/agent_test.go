package agent

import "testing"

func TestParseJSONToolCalls(t *testing.T) {
	text := "Сейчас прочитаю файл.\n```json\n{\"tool_calls\":[{\"name\":\"read_file\",\"arguments\":{\"path\":\"a.txt\"}}]}\n```"
	calls, rest := parseJSONToolCalls(text)
	if len(calls) != 1 {
		t.Fatalf("ожидался 1 вызов, got %d", len(calls))
	}
	if calls[0].Name != "read_file" {
		t.Fatalf("name = %q", calls[0].Name)
	}
	if calls[0].Arguments != `{"path":"a.txt"}` {
		t.Fatalf("arguments = %q", calls[0].Arguments)
	}
	if rest == "" {
		t.Error("рассуждение должно сохраниться")
	}
}

func TestParseJSONToolCallsPlain(t *testing.T) {
	text := `Ответ без инструментов.`
	calls, _ := parseJSONToolCalls(text)
	if len(calls) != 0 {
		t.Fatalf("ожидалось 0 вызовов, got %d", len(calls))
	}
}

func TestParseJSONToolCallsRawJSON(t *testing.T) {
	text := `{"tool_calls":[{"name":"run_command","arguments":{"command":"ls"}}]}`
	calls, _ := parseJSONToolCalls(text)
	if len(calls) != 1 || calls[0].Name != "run_command" {
		t.Fatalf("calls = %+v", calls)
	}
}
