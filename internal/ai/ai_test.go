package ai

import "testing"

func TestOnlyThisComputerIsAllowed(t *testing.T) {
	for u, ok := range map[string]bool{"http://127.0.0.1:11434": true, "http://localhost:1": true, "http://[::1]:5": true, "https://api.openai.com": false, "http://192.168.1.5:11434": false,
		"http://127.0.0.1.evil.com": false, "http://localhost.evil.com": false, "http://0.0.0.0:1": false} {
		if (LocalURL(u) == nil) != ok {
			t.Error(u)
		}
	}
	for _, u := range []string{"http://example.com", "http://93.184.216.34"} {
		if _, err := client.Get(u); err == nil {
			t.Error("reached the internet:", u)
		}
	}
}

func TestInventedTitlesAreRefused(t *testing.T) {
	text := "todo - call electrician - pay school fees - buy printer ink"
	if Grounded("Financial Bills", text) || !Grounded("Pay school fees and buy ink", text) {
		t.Fail()
	}
}
