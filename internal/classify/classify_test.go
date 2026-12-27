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
	if s := HideNumbers("Aadhaar 1234 5678 9012 Ravi 2026-12-04"); s != "Aadhaar Ravi 2026-12-04" {
		t.Error(s)
	}
}

func TestCheck(t *testing.T) {
	for n, want := range map[string]Need{
		"aadhar 1": Read, "Aadhaar2": Read, "Other 3": Read, "New folder scan": Read, "New folder (2)": Read, "aadhar copy copy": Read, "aadhar - Copy - Copy (2)": Read, "IMG_20260512_101112": Read, "WhatsApp Image 2026-05-12 at 10.11.12 AM": Read,
		"Screenshot 2026-05-12 101112": Read, "Copy of scan0001": Read, "3f2a9c71d0b84e55": Read, "20260512_101112": Read, "VID-20260512-WA0004": Read, "electricity bill": Read,
		"Rent agreement Khammam - Copy": Clean, "Copy of Rent agreement Khammam": Clean, "Trip to Goa (2)": Clean, "Trip to Goa copy copy copy": Clean,
		"Chapter 3": Good, "Semester 4": Good, "Teja Reddy Aadhaar Card": Good, "Sunset over ocean 2026-05-12": Good, "Kaveri Stores Invoice 2026-12-04": Good, "Report on photocopy": Good, "Budget (2019)": Good,
	} {
		if got := Check(n); got != want {
			t.Errorf("Check(%q) = %d, want %d", n, got, want)
		}
	}
}

func TestDocName(t *testing.T) {
	for _, c := range [][3]string{
		{"aadhar 1", "Government of India\nRavi Kumar Sample\nDOB: 14/02/1995\nMALE\n0000 1111 2222", "Ravi Kumar Sample Aadhaar Card"},
		{"IMG_1", "INCOME TAX DEPARTMENT\nPermanent Account Number Card\nAAAPZ0000Z\nName\nRAVI KUMAR SAMPLE\nFather's Name\nSURESH SAMPLE\nDate of Birth\n14/02/1995\nGOVT. OF INDIA", "Ravi Kumar Sample PAN Card"},
		{"IMG_2", "INCOME TAX DEPARTMENT GOVT. OF INDIA\nRAVI KUMAR SAMPLE\nSURESH SAMPLE\n14/02/1995\nPermanent Account Number\nAAAPZ0000Z", "Ravi Kumar Sample PAN Card"},
		{"scan", "KAVERI ELECTRONICS\nMain Road, Khammam\nTAX INVOICE\nInvoice No: KE-0091\nInvoice Date: 04/12/2026\nBill To: Ravi Kumar", "Kaveri Electronics Invoice 2026-12-04"},
		{"Screenshot", "Payment successful\nRs 1,250\nPaid to Sri Sai Medicals\n12 December 2026, 6:42 PM", "Sri Sai Medicals Receipt 2026-12-12"},
	} {
		if r := Document(c[0], c[1]); DocName(r) != c[2] || r.Score < 72 {
			t.Errorf("%q gave %q (score %d), want %q", c[0], DocName(r), r.Score, c[2])
		}
	}
}

func TestCaptionName(t *testing.T) {
	for c, want := range map[string]string{
		"A round cake with pink and blue flowers, decorated with fondant.":    "Round cake with pink and blue flowers",
		"A bride in a white dress walks through a stone bridge over water.":   "Bride in white dress walks",
		"This is a black laptop computer with a screen displaying a webpage.": "Black laptop computer with screen displaying webpage",
		"Sunset over ocean": "Sunset over ocean", "Cows resting on a grassy hill": "Cows resting on grassy hill", "An image of a dog": "Dog", "Image": "", "": "", "The": "",
		"A man named John Smith is wearing black": "Man is wearing black",
	} {
		if got := CaptionName(c); got != want {
			t.Errorf("%q gave %q, want %q", c, got, want)
		}
	}
}

func TestPapersThatRunOut(t *testing.T) {
	for _, c := range [][2]string{
		{"INCOME CERTIFICATE\nThis is to certify that Sri Ravi Kumar has an annual income of Rs 80000\nValid for the financial year 2025-26\nDate: 02/06/2025\nTahsildar", "Ravi Kumar Income Certificate 2025-06-02 valid 2025-2026"},
		{"INCOME CERTIFICATE\nThis is to certify that Sri Ravi Kumar has an annual income of Rs 80000\nThis certificate is valid for one year\nDate: 02/06/2025\nTahsildar", "Ravi Kumar Income Certificate 2025-06-02 valid till 2026-06-02"},
		{"DRIVING LICENCE\nLicence No: TS00 0000\nName: Ravi Kumar\nDOB: 14/02/1995\nValid Till: 04/03/2041", "Ravi Kumar Driving Licence valid till 2041-03-04"},
		{"REPUBLIC OF INDIA PASSPORT\nPassport No\nName: Ravi Kumar\n14/02/1995\nDate of Issue Date of Expiry\n01/02/2020 31/01/2030", "Ravi Kumar Passport valid till 2030-01-31"},
		{"Certificate of Insurance\nPolicy No 1\nStar Health\nPeriod of Insurance: From 01/04/2026 00:00 To Midnight of 31/03/2027\nIssue date: 28/03/2026", "Star Health Insurance Policy 2026-03-28 valid 2026-2027"},
		{"BOARD OF SECONDARY EDUCATION\nMemorandum of Marks\nName: Ravi Kumar\nDate: 10/05/2017", "Ravi Kumar 10th Class Marks Memo 2017-05-10"},
		{"BOARD OF SECONDARY EDUCATION\nMemorandum of Marks\nName: LAKSHMI DE-VI\nDate: 10/05/2017", "Lakshmi De-vi 10th Class Marks Memo 2017-05-10"},
	} {
		if got := DocName(Document("scan", c[0])); got != c[1] {
			t.Errorf("got %q, want %q", got, c[1])
		}
	}
	if r := Document("10th class short memo", "Board of Secondary Education\nMarks secured\nName: Ravi Kumar"); r.Type != "10th Class Short Memo" {
		t.Error(r.Type)
	}
	if r := Document("scan", "Statement of Account\nHDFC Bank\nValid from 01/11/2026 to 30/11/2026"); r.Till != "" {
		t.Error("a bank statement does not run out", r.Till)
	}
}

func TestKindsAndPeople(t *testing.T) {
	first := "Sri Chaitanya High School\nProgress Card\nName: Ravi Kumar\nTelugu 88 Hindi 77 English 90 Mathematics 95 Science 91 Social 84\nPromoted next class"
	other := "Sri Chaitanya High School\nProgress Card\nName: Lakshmi Devi\nTelugu 70 Hindi 71 English 80 Mathematics 65 Science 81 Social 94\nDetained"
	m := Marks(first, "Ravi Kumar")
	if s := Share(m, other); s < .6 {
		t.Error("the same kind of paper", s, m)
	}
	if s := Share(m, "Sri Chaitanya High School fee receipt, Telugu medium, paid with thanks"); s > .5 {
		t.Error("another kind of paper", s)
	}
	if n := DocName(Taught("Progress Card", "scan", other)); n != "Lakshmi Devi Progress Card" {
		t.Error(n)
	}
	for _, c := range [][2]string{{WithPeople("Man standing on beach", []string{"Teja"}), "Teja standing on beach"}, {WithPeople("Two young men on bike", []string{"Teja", "Ravi"}), "Teja and Ravi on bike"}, {WithPeople("Birthday cake", []string{"Teja"}), "Teja birthday cake"}} {
		if c[0] != c[1] {
			t.Errorf("%q, want %q", c[0], c[1])
		}
	}
}
