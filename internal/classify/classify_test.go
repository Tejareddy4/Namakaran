package classify

import "testing"

func TestUnclear(t *testing.T) {
	for n, want := range map[string]bool{"download (3)": true, "scan0042": true, "8f14e45fceea167a5a36dedd4bea2543": true, "DOC-20261120-WA0003": true, "New Microsoft Word Document": true, "IMG_2031": true,
		"document_final": true, "1700000000123": true, "Teja resume backend 2026": false, "ShipGlobal_Contract_2026": false, "Rent agreement Khammam": false, "ఆధార్ కార్డు": false, "Rajesh": false, "HDFC Nov 2026": false} {
		if Unclear(n) != want {
			t.Errorf("Unclear(%q) should be %v", n, want)
		}
	}
}

func TestDates(t *testing.T) {
	for _, c := range []struct {
		text  string
		month bool
		want  string
	}{
		{"DOB: 19/07/2002\nDate of issue: 05-03-2024", false, "2024-03-05"}, {"Due Date 22/12/2026\nBill Date 08/12/2026", true, "2026-12"}, {"From 01/11/2026 To 30/11/2026", true, "2026-11"},
		{"held on 3rd September 2026", false, "2026-09-03"}, {"Date: 31/02/2026", false, ""}, {"no date", false, ""}, {"DOB 19/07/2002", false, ""},
	} {
		if got := BestDate(c.text, "", c.month); got != c.want {
			t.Errorf("%q gave %q, want %q", c.text, got, c.want)
		}
	}
}

func TestNames(t *testing.T) {
	if s := SafeName(`con`); s == "con" {
		t.Error("reserved name")
	}
	if s := SafeName("a/b:c*?. "); s != "a b c" {
		t.Error(s)
	}
	if s := SafeFolder(`../../x\..\y`); s != "x/y" {
		t.Error(s)
	}
	if s := HideNumbers("Aadhaar 1234 5678 9012 Ravi 2026-12-04"); s != "Aadhaar Ravi 2026-12-04" {
		t.Error(s)
	}
}
