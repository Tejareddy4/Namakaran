// Package classify decides what a document is, using word rules only. No AI, so it is instant.
package classify

// Type is one kind of document.
type Type struct {
	Label   string // used in the new name
	Folder  string
	Monthly bool     // name with year and month instead of the full date
	Strong  []string // 3 points each
	Medium  []string // 2 points each
	Weak    []string // 1 point each
}

// Types covers common Indian and general paperwork.
var Types = []Type{
	{Label: "Aadhaar Card", Folder: "Identity", Strong: []string{"unique identification authority of india", "uidai", "aadhaar no", "your aadhaar", "ఆధార్", "आधार"}, Medium: []string{"aadhaar", "aadhar", "enrolment no"}, Weak: []string{"vid", "date of birth"}},
	{Label: "PAN Card", Folder: "Identity", Strong: []string{"permanent account number card", "pan card"}, Medium: []string{"permanent account number", "income tax department"}, Weak: []string{"govt of india", "father s name"}},
	{Label: "Passport", Folder: "Identity", Strong: []string{"passport no", "republic of india passport"}, Medium: []string{"passport", "place of issue"}, Weak: []string{"nationality", "surname"}},
	{Label: "Voter ID", Folder: "Identity", Strong: []string{"election commission of india", "elector photo identity card", "epic no"}, Medium: []string{"elector", "voter id", "assembly constituency"}},
	{Label: "Driving Licence", Folder: "Identity", Strong: []string{"driving licence", "driving license"}, Medium: []string{"licence no", "transport department", "lmv"}, Weak: []string{"badge no", "mcwg"}},
	{Label: "Vehicle Registration", Folder: "Vehicle", Strong: []string{"certificate of registration", "registration certificate"}, Medium: []string{"chassis no", "engine no", "chassis number"}, Weak: []string{"regn no", "unladen weight"}},
	{Label: "Ration Card", Folder: "Identity", Strong: []string{"ration card", "food security card"}, Medium: []string{"civil supplies", "fp shop"}},

	{Label: "Income Certificate", Folder: "Certificates", Strong: []string{"income certificate"}, Medium: []string{"annual income", "tahsildar"}, Weak: []string{"meeseva", "mandal"}},
	{Label: "EWS Certificate", Folder: "Certificates", Strong: []string{"economically weaker section", "ews certificate"}, Weak: []string{"tahsildar", "meeseva"}},
	{Label: "Community Certificate", Folder: "Certificates", Strong: []string{"community nativity and date of birth certificate", "community certificate"}, Weak: []string{"tahsildar", "meeseva"}},
	{Label: "Residence Certificate", Folder: "Certificates", Strong: []string{"residence certificate", "domicile certificate"}, Weak: []string{"tahsildar", "meeseva"}},
	{Label: "Birth Certificate", Folder: "Certificates", Strong: []string{"birth certificate", "certificate of birth"}, Medium: []string{"registrar of births"}},
	{Label: "Certificate", Folder: "Certificates", Strong: []string{"certificate of completion", "certificate of participation", "certificate of achievement", "has successfully completed"}, Medium: []string{"this is to certify", "internship certificate", "certificate of"}, Weak: []string{"certificate", "awarded"}},

	{Label: "Bank Statement", Folder: "Finance/Bank Statements", Monthly: true, Strong: []string{"statement of account", "account statement", "bank statement"}, Medium: []string{"opening balance", "closing balance", "withdrawal amt", "ifsc"}, Weak: []string{"debit", "credit", "deposit", "withdrawal", "branch", "neft", "upi", "balance"}},
	{Label: "Credit Card Statement", Folder: "Finance/Credit Cards", Monthly: true, Strong: []string{"credit card statement", "minimum amount due", "total amount due"}, Medium: []string{"credit limit", "available credit limit", "payment due date"}, Weak: []string{"statement date", "reward points"}},
	{Label: "Loan", Folder: "Finance/Loans", Strong: []string{"loan agreement", "loan account statement", "loan sanction", "sanction letter", "amortization schedule", "repayment schedule"}, Medium: []string{"loan account", "crop loan", "rate of interest", "loan amount", "kisan credit card"}, Weak: []string{"emi", "borrower", "principal", "interest", "tenure"}},
	{Label: "Payslip", Folder: "Finance/Salary", Monthly: true, Strong: []string{"payslip", "salary slip", "pay slip", "earnings and deductions"}, Medium: []string{"net pay", "basic pay", "gross earnings", "provident fund", "professional tax"}, Weak: []string{"deductions", "hra", "employee id", "uan"}},
	{Label: "Form 16", Folder: "Finance/Tax", Strong: []string{"form no 16", "form 16"}, Medium: []string{"certificate under section 203", "tax deducted at source"}, Weak: []string{"assessment year", "deductor"}},
	{Label: "Income Tax Return", Folder: "Finance/Tax", Strong: []string{"income tax return acknowledgement", "indian income tax return", "itr v"}, Medium: []string{"income tax return", "assessment year", "form 26as", "annual information statement"}, Weak: []string{"total income", "refund", "acknowledgement number"}},
	{Label: "GST Return", Folder: "Finance/Tax", Monthly: true, Strong: []string{"gstr 3b", "gstr 1", "form gstr"}, Medium: []string{"outward supplies", "input tax credit"}, Weak: []string{"gstin", "tax period"}},
	{Label: "Insurance Policy", Folder: "Finance/Insurance", Strong: []string{"policy schedule", "insurance policy", "certificate of insurance", "sum insured", "sum assured"}, Medium: []string{"policy number", "policy no", "insured name", "premium receipt", "own damage premium"}, Weak: []string{"premium", "nominee", "insurance", "irdai"}},
	{Label: "Electricity Bill", Folder: "Finance/Bills", Monthly: true, Strong: []string{"electricity bill", "units consumed", "tgspdcl", "tsspdcl", "tgnpdcl", "tsnpdcl", "apspdcl", "apepdcl", "bescom", "tangedco"}, Medium: []string{"energy charges", "consumer no", "service no", "previous reading", "power distribution"}, Weak: []string{"meter", "electricity", "units"}},
	{Label: "Phone or Internet Bill", Folder: "Finance/Bills", Monthly: true, Strong: []string{"broadband bill", "postpaid bill", "mobile bill"}, Medium: []string{"data usage", "broadband", "postpaid", "monthly rental"}, Weak: []string{"bill period", "airtel", "jio", "bsnl", "act fibernet"}},
	{Label: "Quotation", Folder: "Finance/Quotations", Strong: []string{"quotation", "price quote"}, Medium: []string{"valid for", "estimate no", "proforma"}, Weak: []string{"unit price", "amount", "qty", "gstin"}},
	{Label: "Purchase Order", Folder: "Finance/Purchase Orders", Strong: []string{"purchase order"}, Medium: []string{"po number", "po no", "delivery date"}, Weak: []string{"qty", "ship to", "vendor"}},
	{Label: "Invoice", Folder: "Finance/Invoices", Strong: []string{"tax invoice", "invoice no", "invoice number", "invoice date"}, Medium: []string{"bill to", "invoice", "hsn", "bill no"}, Weak: []string{"gstin", "qty", "subtotal", "cgst", "igst", "amount due", "sold by"}},
	{Label: "Receipt", Folder: "Finance/Receipts", Strong: []string{"payment receipt", "cash receipt", "fee receipt", "receipt no", "received with thanks"}, Medium: []string{"receipt", "transaction id", "payment successful", "amount paid"}, Weak: []string{"utr", "paid", "upi"}},
	{Label: "Shipping Label", Folder: "Work/Shipping", Strong: []string{"air waybill", "airway bill", "awb no", "shipping bill", "bill of lading"}, Medium: []string{"consignee", "shipper", "awb", "volumetric weight"}, Weak: []string{"tracking", "gross weight", "port of loading"}},

	{Label: "Resume", Folder: "Resumes", Strong: []string{"curriculum vitae", "resume", "career objective", "professional summary"}, Medium: []string{"work experience", "technical skills", "professional experience", "declaration i hereby"}, Weak: []string{"education", "skills", "projects", "linkedin", "github", "certifications", "languages known"}},
	{Label: "Cover Letter", Folder: "Resumes", Strong: []string{"cover letter", "dear hiring manager", "i am writing to apply"}, Medium: []string{"hiring team", "i am excited to apply"}},
	{Label: "Offer Letter", Folder: "Work/Letters", Strong: []string{"offer letter", "letter of offer", "appointment letter", "pleased to offer you"}, Medium: []string{"date of joining", "probation", "annual ctc", "cost to company"}, Weak: []string{"designation", "compensation", "joining"}},
	{Label: "Experience Letter", Folder: "Work/Letters", Strong: []string{"experience letter", "relieving letter", "experience certificate", "relieved from"}, Medium: []string{"was employed with", "last working day"}, Weak: []string{"designation"}},
	{Label: "Meeting Notes", Folder: "Work/Meetings", Strong: []string{"minutes of the meeting", "minutes of meeting", "meeting minutes", "meeting notes", "committee meeting"}, Medium: []string{"action items", "agenda", "attendees"}, Weak: []string{"present", "next meeting", "discussed"}},
	{Label: "Project Report", Folder: "Work/Reports", Strong: []string{"project report", "bonafide record", "table of contents"}, Medium: []string{"executive summary", "literature survey", "abstract"}, Weak: []string{"conclusion", "methodology", "introduction"}},

	{Label: "Marks Memo", Folder: "Education/Marks", Strong: []string{"memorandum of marks", "marks memo", "memorandum of grades", "grade sheet", "statement of marks", "marks sheet", "marksheet"}, Medium: []string{"cgpa", "sgpa", "board of intermediate", "board of secondary education", "marks secured"}, Weak: []string{"semester", "hall ticket no", "credits", "grade", "roll no"}},
	{Label: "Degree Certificate", Folder: "Education/Certificates", Strong: []string{"provisional certificate", "degree of bachelor", "consolidated memorandum", "transfer certificate", "bonafide certificate", "study certificate"}, Medium: []string{"has been conferred", "conduct certificate"}, Weak: []string{"university", "college"}},
	{Label: "Hall Ticket", Folder: "Education/Exams", Strong: []string{"admit card", "e admit card", "e call letter"}, Medium: []string{"hall ticket", "examination centre", "exam centre", "reporting time", "gate closing time", "exam city"}, Weak: []string{"candidate", "invigilator", "shift"}},
	{Label: "Exam Application", Folder: "Education/Exams", Strong: []string{"application form for the examination", "registration successful"}, Medium: []string{"application number", "registration number", "post applied", "recruitment board", "application fee"}, Weak: []string{"candidate", "category", "exam"}},
	{Label: "Question Paper", Folder: "Education/Question Papers", Strong: []string{"question paper", "answer all questions", "answer any five"}, Medium: []string{"max marks", "maximum marks", "time 3 hours", "part a"}, Weak: []string{"each question carries", "marks"}},
	{Label: "Study Notes", Folder: "Education/Notes", Strong: []string{"lecture notes", "study material", "learning objectives"}, Medium: []string{"syllabus", "unit i", "unit 1", "chapter 1"}, Weak: []string{"definition", "example", "exercise"}},

	{Label: "Prescription", Folder: "Medical", Strong: []string{"prescription", "tab 1 0 1", "after food"}, Medium: []string{"dosage", "consultation", "opd", "diagnosis", "complaints"}, Weak: []string{"tablet", "patient", "dr", "hospital", "clinic", "mg"}},
	{Label: "Lab Report", Folder: "Medical", Strong: []string{"laboratory report", "lab report", "haemoglobin", "hemoglobin", "reference range", "biological reference interval"}, Medium: []string{"specimen", "sample collected", "test name", "platelet count", "diagnostics"}, Weak: []string{"patient", "pathologist", "ref by", "result"}},
	{Label: "Discharge Summary", Folder: "Medical", Strong: []string{"discharge summary"}, Medium: []string{"date of admission", "date of discharge", "course in hospital"}, Weak: []string{"patient", "diagnosis"}},

	{Label: "Travel Ticket", Folder: "Travel", Strong: []string{"boarding pass", "electronic reservation slip", "e ticket", "pnr no", "irctc"}, Medium: []string{"pnr", "passenger name", "boarding point", "train no", "flight no", "bus ticket"}, Weak: []string{"departure", "arrival", "seat", "coach"}},
	{Label: "Hotel Booking", Folder: "Travel", Strong: []string{"hotel booking", "hotel voucher", "booking confirmation"}, Medium: []string{"check in", "check out", "room type"}, Weak: []string{"guest", "nights"}},

	{Label: "Rental Agreement", Folder: "Legal", Strong: []string{"rental agreement", "lease deed", "lease agreement", "rent agreement"}, Medium: []string{"lessor", "lessee", "monthly rent", "tenant"}, Weak: []string{"security deposit", "owner"}},
	{Label: "Non-Disclosure Agreement", Folder: "Legal", Strong: []string{"non disclosure agreement", "nda agreement"}, Medium: []string{"confidential information", "disclosing party", "receiving party"}},
	{Label: "Land Record", Folder: "Property", Strong: []string{"pattadar", "encumbrance certificate", "sale deed", "adangal", "pahani", "title deed", "పట్టాదారు"}, Medium: []string{"survey no", "khata no", "extent acres", "sub registrar", "guntas"}, Weak: []string{"village", "mandal", "schedule of property"}},
	{Label: "Agreement", Folder: "Legal", Strong: []string{"this agreement is made", "agreement is entered into", "memorandum of understanding", "service agreement"}, Medium: []string{"hereinafter", "in witness whereof", "party of the first part", "governing law", "affidavit", "power of attorney"}, Weak: []string{"agreement", "witness", "termination"}},
	{Label: "Application Letter", Folder: "Personal/Letters", Strong: []string{"yours faithfully", "yours sincerely", "respected sir"}, Medium: []string{"i request you", "kindly", "dear sir"}, Weak: []string{"subject", "sub"}},
	{Label: "To-do List", Folder: "Personal/Notes", Strong: []string{"to do list", "todo", "shopping list"}, Medium: []string{"reminder"}, Weak: []string{"buy", "call", "pay"}},
}

// Folders is the short list shown in the screen and offered to the local AI model.
var Folders = []string{
	"Identity", "Certificates", "Finance/Bank Statements", "Finance/Credit Cards", "Finance/Loans", "Finance/Salary",
	"Finance/Tax", "Finance/Insurance", "Finance/Bills", "Finance/Quotations", "Finance/Purchase Orders", "Finance/Invoices",
	"Finance/Receipts", "Work/Letters", "Work/Meetings", "Work/Reports", "Work/Shipping", "Resumes", "Education/Marks",
	"Education/Certificates", "Education/Exams", "Education/Question Papers", "Education/Notes", "Medical", "Travel",
	"Legal", "Property", "Vehicle", "Personal/Letters", "Personal/Notes",
}

// Kind groups files by extension.
func Kind(ext string) string { return kinds[ext] }

var kinds = func() map[string]string {
	m := map[string]string{}
	for k, list := range map[string][]string{
		"doc":     {"pdf", "doc", "docx", "odt", "rtf", "txt", "md", "eml", "msg"},
		"sheet":   {"xls", "xlsx", "csv", "ods"},
		"slides":  {"ppt", "pptx", "odp"},
		"image":   {"jpg", "jpeg", "png", "gif", "webp", "bmp", "heic", "tif", "tiff"},
		"video":   {"mp4", "mkv", "avi", "mov", "wmv", "webm", "3gp", "m4v"},
		"audio":   {"mp3", "wav", "m4a", "aac", "flac", "ogg", "opus", "wma"},
		"archive": {"zip", "rar", "7z", "tar", "gz", "tgz"},
		"app":     {"exe", "msi", "apk", "iso", "msix", "appx"},
		"ebook":   {"epub", "mobi", "azw3"},
		"design":  {"psd", "ai", "fig", "xd", "cdr", "svg", "eps", "indd"},
		"font":    {"ttf", "otf", "woff", "woff2"},
		"code":    {"java", "py", "js", "ts", "jsx", "tsx", "php", "css", "sql", "json", "xml", "yml", "yaml", "sh", "bat", "ps1", "html", "htm", "go", "rs", "c", "cpp", "ipynb", "log"},
	} {
		for _, e := range list {
			m[e] = k
		}
	}
	return m
}()
