package docgen

import (
	"strings"
	"testing"
	"time"
)

func d(y, m, day int) *time.Time {
	t := time.Date(y, time.Month(m), day, 0, 0, 0, 0, time.UTC)
	return &t
}

var emp = EmployeeInfo{
	Prefix: "Mr.", FirstName: "Somchai", LastName: "Jaidee", Position: "Developer", Department: "Engineering",
	Salary: 50000, EmploymentDate: d(2022, 7, 1), ResignationDate: d(2026, 10, 31),
}
var sc = &ServiceChargeInfo{Month: 10, Year: 2026, Amount: 1500.5}
var now = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)

func texts(ps []Para) []string {
	var out []string
	for _, p := range ps {
		if !p.Blank {
			out = append(out, p.Text)
		}
	}
	return out
}

func assertTexts(t *testing.T, got []Para, want []string) {
	t.Helper()
	g := texts(got)
	if len(g) != len(want) {
		t.Fatalf("got %d text paragraphs, want %d:\n%q", len(g), len(want), g)
	}
	for i := range want {
		if g[i] != want[i] {
			t.Errorf("para %d:\n got: %q\nwant: %q", i, g[i], want[i])
		}
	}
}

var wantSignature = []string{
	"Sincerely yours,", "Preechayaporn Poungponprom", "Assistant Director of Human Resources",
	"Bangkok Marriott Marquis Queen's Park",
}

func TestSalaryCertWithServiceCharge(t *testing.T) {
	ps := SalaryCert(NewSalaryData(emp, sc, nil, now))
	if len(ps) != 19 {
		t.Errorf("len = %d, want 19", len(ps))
	}
	if ps[0].Size != 15 || !ps[0].Center {
		t.Errorf("title = %+v", ps[0])
	}
	assertTexts(t, ps, append([]string{
		"SALARY CERTIFICATE",
		"November 30, 2026",
		"To Whom It May Concern",
		"This is to certify that Mr. Somchai Jaidee has been employed by TCC Hotel Asset Management Company Limited as the company managing Bangkok Marriott Marquis Queen's Park since July 01, 2022 to present in the position of Developer in the Engineering Department.",
		"His current monthly remuneration consists of a base salary of THB 50,000.00 and a service charge of THB 1,500.50 (as of October 2026), totalling THB 51,500.50 per month.",
		"During his stay, any assistance extended to him would be greatly appreciated. Should you require any further information, please feel free to contact me.",
	}, wantSignature...))
}

func TestSalaryCertOverridesAndNoServiceCharge(t *testing.T) {
	tf := map[string]string{"prefix": "Ms.", "employment_date": "2023-01-15"}
	ps := SalaryCert(NewSalaryData(emp, nil, tf, now))
	if len(ps) != 19 {
		t.Errorf("len = %d, want 19", len(ps))
	}
	g := texts(ps)
	if want := "This is to certify that Ms. Somchai Jaidee has been employed by TCC Hotel Asset Management Company Limited as the company managing Bangkok Marriott Marquis Queen's Park since January 15, 2023 to present in the position of Developer in the Engineering Department."; g[3] != want {
		t.Errorf("cert para = %q", g[3])
	}
	if want := "Her current monthly base salary is THB 50,000.00."; g[4] != want {
		t.Errorf("income = %q", g[4])
	}
}

func TestSalaryCertNoSalary(t *testing.T) {
	e := emp
	e.Salary = 0
	ps := SalaryCert(NewSalaryData(e, sc, nil, now))
	if len(ps) != 17 {
		t.Errorf("len = %d, want 17 (no income paragraph)", len(ps))
	}
}

func TestEmpCert(t *testing.T) {
	ps := EmpCert(NewEmpCertData(emp, nil, now))
	assertTexts(t, ps, append([]string{
		"EMPLOYMENT CERTIFICATE",
		"November 30, 2026",
		"To Whom It May Concern",
		"This is to certify that Mr. Somchai Jaidee has been employed by Bangkok Marriott Marquis Queen's Park since July 01, 2022 to October 31, 2026 in the position of Developer in the Engineering Department.",
		"Mr. Jaidee resigned on his own accord and we wish every success in his future endeavor. We wish to express our appreciation for his contribution during the employment with us and our best wishes are accompanying him for the future career.",
	}, wantSignature...))

	tf := map[string]string{"last_working_date": "2026-11-15"}
	g := texts(EmpCert(NewEmpCertData(emp, tf, now)))
	if want := "to November 15, 2026 in"; !strings.Contains(g[3], want) {
		t.Errorf("override not applied: %q", g[3])
	}
}

func TestVisaLetter(t *testing.T) {
	e := emp
	e.Prefix = "Mrs_" // underscores in stored prefix become dots
	v := VisaInfo{CreatedAt: time.Date(2026, 11, 29, 3, 0, 0, 0, time.UTC), Country: "Japan",
		DepartureDate: d(2026, 12, 10), LastTravelDate: d(2026, 12, 18), ArrivalDate: d(2026, 12, 19), OnDutyDate: "2026-12-20"}
	ps := VisaLetter(NewVisaData(e, sc, v))
	assertTexts(t, ps, append([]string{
		"VISA APPLICATION LETTER",
		"November 29, 2026",
		"To Whom It May Concern",
		"This is to certify that Mrs. Somchai Jaidee has been employed by TCC Hotel Asset Management Company Limited as the company managing Bangkok Marriott Marquis Queen's Park since July 1, 2022 to present in the position of Developer in the Engineering Department. Her current salary is THB 50,000.00 and service charge as of October 2026 is THB 1,500.50.",
		"Mrs. Somchai Jaidee has entitled to take the vacation for traveling to Japan on December 10, 2026 to December 18, 2026 and Mrs. will arrive to Thailand on December 19, 2026. After that, Mrs. will continue her duty on December 20, 2026.",
		"I hereby certify that the above mentioned are true and correct. Should you require any further information, please feel free to contact me.",
	}, wantSignature...))
}

func TestSupported(t *testing.T) {
	for _, dt := range []string{DocSalaryCert, DocEmpCert, DocVisaLetter} {
		if !Supported(dt) {
			t.Errorf("%s unsupported", dt)
		}
	}
	if Supported("payslip_copy") {
		t.Error("payslip_copy supported")
	}
	if !NeedsServiceCharge(DocSalaryCert) || !NeedsServiceCharge(DocVisaLetter) || NeedsServiceCharge(DocEmpCert) {
		t.Error("NeedsServiceCharge wrong")
	}
}
