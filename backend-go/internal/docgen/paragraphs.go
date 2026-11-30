package docgen

import (
	"fmt"
	"strings"
)

// Para is one paragraph. Blank paragraphs are vertical gaps.
type Para struct {
	Text   string
	Size   float64 // 0 means the body size (11pt)
	Center bool
	Blank  bool
}

var blank = Para{Blank: true}

func text(s string) Para  { return Para{Text: s} }
func title(s string) Para { return Para{Text: s, Size: 15, Center: true} }

func signature() []Para {
	return []Para{
		text("Sincerely yours,"), blank, blank, blank,
		text("Preechayaporn Poungponprom"),
		text("Assistant Director of Human Resources"),
		text("Bangkok Marriott Marquis Queen's Park"),
	}
}

type pronounSet struct{ subj, obj, poss string }

func pronouns(prefix string) pronounSet {
	p := strings.ToLower(prefix)
	if strings.Contains(p, "mrs") || strings.Contains(p, "ms") {
		return pronounSet{"she", "her", "her"}
	}
	return pronounSet{"he", "him", "his"}
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func SalaryCert(d SalaryData) []Para {
	p := pronouns(d.Prefix)
	income := ""
	switch {
	case d.Salary != "" && d.SvcMonthly != "":
		income = fmt.Sprintf("%s current monthly remuneration consists of a base salary of THB %s and a service charge of THB %s (as of %s), totalling THB %s per month.",
			capitalize(p.poss), d.Salary, d.SvcMonthly, d.SvcPeriod, d.TotalIncome)
	case d.Salary != "":
		income = fmt.Sprintf("%s current monthly base salary is THB %s.", capitalize(p.poss), d.Salary)
	}
	out := []Para{
		title("SALARY CERTIFICATE"), blank,
		text(d.DateNow), blank,
		text("To Whom It May Concern"), blank,
		text(fmt.Sprintf("This is to certify that %s %s %s has been employed by TCC Hotel Asset Management Company Limited as the company managing Bangkok Marriott Marquis Queen's Park since %s to present in the position of %s in the %s Department.",
			d.Prefix, d.FirstName, d.LastName, d.EmploymentDate, d.Position, d.Department)),
		blank,
	}
	if income != "" {
		out = append(out, text(income), blank)
	}
	out = append(out,
		text(fmt.Sprintf("During %s stay, any assistance extended to %s would be greatly appreciated. Should you require any further information, please feel free to contact me.", p.poss, p.obj)),
		blank)
	return append(out, signature()...)
}

func EmpCert(d EmpCertData) []Para {
	p := pronouns(d.Prefix)
	out := []Para{
		title("EMPLOYMENT CERTIFICATE"), blank,
		text(d.DateNow), blank,
		text("To Whom It May Concern"), blank,
		text(fmt.Sprintf("This is to certify that %s %s %s has been employed by Bangkok Marriott Marquis Queen's Park since %s to %s in the position of %s in the %s Department.",
			d.Prefix, d.FirstName, d.LastName, d.EmploymentDate, d.LastWorkingDate, d.Position, d.Department)),
		blank,
		text(fmt.Sprintf("%s %s resigned on %s own accord and we wish every success in %s future endeavor. We wish to express our appreciation for %s contribution during the employment with us and our best wishes are accompanying %s for the future career.",
			d.Prefix, d.LastName, p.poss, p.poss, p.poss, p.obj)),
		blank,
	}
	return append(out, signature()...)
}

func VisaLetter(d VisaData) []Para {
	p := pronouns(d.Prefix)
	out := []Para{
		title("VISA APPLICATION LETTER"), blank,
		text(d.DateNow), blank,
		text("To Whom It May Concern"), blank,
		text(fmt.Sprintf("This is to certify that %s %s %s has been employed by TCC Hotel Asset Management Company Limited as the company managing Bangkok Marriott Marquis Queen's Park since July 1, 2022 to present in the position of %s in the %s Department. %s current salary is THB %s and service charge as of %s is THB %s.",
			d.Prefix, d.FirstName, d.LastName, d.Position, d.Department, capitalize(p.poss), d.Salary, d.SvcPeriod, d.SvcMonthly)),
		blank,
		text(fmt.Sprintf("%s %s %s has entitled to take the vacation for traveling to %s on %s to %s and %s will arrive to Thailand on %s. After that, %s will continue %s duty on %s.",
			d.Prefix, d.FirstName, d.LastName, d.Country, d.DepartureDate, d.LastTravelDate, d.Prefix, d.ArrivalDate, d.Prefix, p.poss, d.OnDutyDate)),
		blank,
		text("I hereby certify that the above mentioned are true and correct. Should you require any further information, please feel free to contact me."),
		blank,
	}
	return append(out, signature()...)
}
