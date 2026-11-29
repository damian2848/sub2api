package service

import "testing"

func TestParsePelicanOutputCollectsContentAndCompletion(t *testing.T) {
	body := `data: {"type":"content","text":"<svg>"}` + "\n\n" +
		`data: {"type":"content","text":"</svg>"}` + "\n\n" +
		`data: {"type":"test_complete","success":true}` + "\n\n"
	out, msg := parsePelicanOutput(body)
	if out != "<svg></svg>" {
		t.Fatalf("output = %q", out)
	}
	if msg != "" {
		t.Fatalf("message = %q", msg)
	}
}

func TestParsePelicanOutputReportsIncompleteStream(t *testing.T) {
	body := `data: {"type":"content","text":"partial"}` + "\n\n"
	if _, msg := parsePelicanOutput(body); msg == "" {
		t.Fatal("expected an incomplete-stream message")
	}
}

func TestIntelligenceTestPromptAddsContract(t *testing.T) {
	html := intelligenceTestPrompt(&PelicanTestConfig{QuestionKind: "pelican", Prompt: "draw"})
	if html != "draw\n\n"+PelicanDeliveryContract {
		t.Fatalf("html prompt = %q", html)
	}
	candy := intelligenceTestPrompt(&PelicanTestConfig{QuestionKind: "candy", Prompt: "q"})
	if candy != "q\n\n只输出最终整数，不要解释。" {
		t.Fatalf("candy prompt = %q", candy)
	}
}

func TestIntelligenceTestOutputError(t *testing.T) {
	if got := intelligenceTestOutputError(&PelicanTestConfig{QuestionKind: "candy", Prompt: "q"}, "二十一颗"); got != "" {
		t.Fatalf("candy answer accepted: %q", got)
	}
	if got := intelligenceTestOutputError(&PelicanTestConfig{QuestionKind: "candy", Prompt: "q"}, "22"); got == "" {
		t.Fatal("wrong candy answer should fail")
	}
	if got := intelligenceTestOutputError(&PelicanTestConfig{QuestionKind: "pelican", Prompt: "draw"}, "not html"); got == "" {
		t.Fatal("non-HTML pelican answer should fail")
	}
	if got := intelligenceTestOutputError(&PelicanTestConfig{QuestionKind: "pelican", Prompt: "draw"}, "<html></html>"); got != "" {
		t.Fatalf("HTML answer rejected: %q", got)
	}
}
