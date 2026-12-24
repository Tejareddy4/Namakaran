package ai

import "testing"

func TestOnlyThisComputerIsAllowed(t *testing.T) {
	for _, u := range []string{"http://example.com", "http://93.184.216.34", "http://192.168.1.5:11434", "http://127.0.0.1.evil.com"} {
		if _, err := client.Get(u); err == nil {
			t.Error("the naming client reached", u)
		}
	}
}

func TestInventedTitlesAreRefused(t *testing.T) {
	text := "todo - call electrician - pay school fees - buy printer ink"
	if grounded("Financial Bills", text) || !grounded("Pay school fees and buy ink", text) {
		t.Fail()
	}
}
