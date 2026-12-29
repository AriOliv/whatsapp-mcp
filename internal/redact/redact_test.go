package redact

import (
	"strings"
	"testing"
)

// All numbers are published test numbers or made up.
func TestTextHides(t *testing.T) {
	for _, c := range []struct{ in, secret string }{
		{"4111111111111111", "1111"},
		{"card 4111 1111 1111 1111 12/27 123", "1111"},
		{"card 4111 1111 1111 1111 12/27 123", "12/27"},
		{"card 4111 1111 1111 1111 12/27 123", " 123"},
		{"5555-5555-5555-4444", "4444"},
		{"4111\n1111\n1111\n1111", "1111"},
		{"4111 1111 1111 1112", "1112"}, // one digit mistyped
		{"amex 378282246310005", "0005"},
		{"rupay 6521111111111128", "1128"},
		{"cvv 987", "987"},
		{"987 is the CVV", "987"},
		{"Your OTP is 482913. Do not share", "482913"},
		{"123-456 is your verification code", "123-456"},
		{"UPI PIN: 4821", "4821"},
		{"my pin is 4821", "4821"},
		{"password: hunter2!", "hunter2"},
		{"Password is hunter2", "hunter2"},
		{"a/c no. 123456789012", "123456789012"},
		{"2341 2341 2346", "2346"},
		{"aadhaar 234123412340", "234123412340"},
		{"PAN ABCPE1234F", "ABCPE1234F"},
		{"key ghp_abcdefghijklmnopqrstuvwxyz0123456789", "ghp_"},
	} {
		got := Text(c.in)
		if strings.Contains(got, c.secret) {
			t.Errorf("Text(%q) = %q, still shows %q", c.in, got, c.secret)
		}
		if again := Text(got); again != got {
			t.Errorf("not stable: %q -> %q", got, again)
		}
	}
}

func TestTextKeeps(t *testing.T) {
	for _, s := range []string{
		"", "We will leave at 10:15.", "Call me on +91 98765 43210", "919876543210",
		"5511987654321", "Rs 125000 for 2026", "pin code 560001", "order 1234567890123456",
		"https://example.com/view/4111111111111111", "Meet on 12/27", "forgot my password again",
		`no connected WhatsApp account "5511900000001"`,
	} {
		if got := Text(s); got != s {
			t.Errorf("Text(%q) = %q, want unchanged", s, got)
		}
	}
}

func TestMessagesHidesCodesNearACard(t *testing.T) {
	got := Messages([]string{"4111111111111111", "12/27", "123", "ok 5 min", "a", "b", "c", "456"})
	for _, i := range []int{0, 1, 2} {
		if !strings.Contains(got[i], "hidden") {
			t.Errorf("message %d = %q, want hidden", i, got[i])
		}
	}
	if got[3] != "ok 5 min" || got[7] != "456" {
		t.Errorf("unrelated messages changed: %q", got)
	}
}

func TestJSON(t *testing.T) {
	in := `{"id":"4111111111111111","messages":[{"body":"4111111111111111","ts_millis":1798301794233}],"answers":{"Card PIN":"99"}}`
	b, ok := JSON([]byte(in))
	got := string(b)
	if !ok || strings.Count(got, "4111111111111111") != 1 || !strings.Contains(got, "1798301794233") || strings.Contains(got, `"99"`) {
		t.Errorf("JSON = %s", got)
	}
	same := `{"z":1, "a":"hello"}`
	if b, ok := JSON([]byte(same)); !ok || string(b) != same {
		t.Errorf("clean JSON rewritten: %s", b)
	}
	if _, ok := JSON([]byte("plain text")); ok {
		t.Error("plain text reported as JSON")
	}
}
