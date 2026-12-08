package service

import "testing"

func TestParseModelJSONTruncated(t *testing.T) {
	raw := `{"summary":"This crop looks stressed from nitrogen deficiency.","evidence":["History-based loan risk is medium.","Notes match nitrogen deficiency."],"note_alignment":"The retrieved notes match nitrogen deficiency.`
	got, err := parseModelJSON(raw)
	if err != nil {
		t.Fatalf("parseModelJSON: %v", err)
	}
	if got["summary"] == nil || got["summary"] == "" {
		t.Fatalf("expected repaired summary, got %#v", got)
	}
}

func TestParseModelJSONThinkBlock(t *testing.T) {
	raw := "<think>planning</think>\n{\"summary\":\"This crop looks okay.\",\"evidence\":[\"Risk is low.\"],\"note_alignment\":\"Notes agree.\"}"
	got, err := parseModelJSON(raw)
	if err != nil {
		t.Fatalf("parseModelJSON: %v", err)
	}
	if got["summary"] != "This crop looks okay." {
		t.Fatalf("summary=%v", got["summary"])
	}
}
