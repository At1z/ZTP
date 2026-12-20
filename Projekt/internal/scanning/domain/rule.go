package domain

// Severity says how dangerous a violation is.
type Severity string

// Severities, from the least to the most dangerous.
const (
	SeverityLow      Severity = "LOW"
	SeverityMedium   Severity = "MEDIUM"
	SeverityHigh     Severity = "HIGH"
	SeverityCritical Severity = "CRITICAL"
)

// Rule is one security check of a resource. A rule reports only what it can prove:
// an Unknown value (a variable or a reference) is never a violation.
type Rule interface {
	ID() string
	Severity() Severity
	// Check returns the violations of the resource; none when the rule does not apply to it.
	Check(r Resource) []Violation
}

// Violation is a broken rule found by one scan, at one resource.
type Violation struct {
	RuleID   string
	Severity Severity
	File     string
	Line     int
	Resource string // resource address, e.g. aws_s3_bucket.logs
	Message  string
}

// violationOf describes a violation of rule at the resource.
func violationOf(rule Rule, r Resource, line int, message string) Violation {
	return Violation{
		RuleID:   rule.ID(),
		Severity: rule.Severity(),
		File:     r.File,
		Line:     line,
		Resource: r.Address(),
		Message:  message,
	}
}
