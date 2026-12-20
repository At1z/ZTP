package domain

import (
	"encoding/json"
	"slices"
)

// AdminIAMPolicy requires that an IAM policy does not allow every action on every resource.
// Reads a policy written as a JSON string (also a heredoc); jsonencode(...) and data sources are
// Unknown, so they are not checked.
type AdminIAMPolicy struct{}

// ID of the rule.
func (AdminIAMPolicy) ID() string { return "IAM_ADMIN_POLICY" }

// Severity of the rule.
func (AdminIAMPolicy) Severity() Severity { return SeverityCritical }

// Check reports a statement with Effect "Allow", Action "*" and Resource "*".
func (rule AdminIAMPolicy) Check(r Resource) []Violation {
	if !r.isOneOf("aws_iam_policy", "aws_iam_role_policy", "aws_iam_user_policy", "aws_iam_group_policy") {
		return nil
	}
	text, ok := stringAttribute(r.Body, "policy")
	if !ok || !allowsEverything(text) {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line, `the policy allows every action ("*") on every resource ("*")`)}
}

// policyDocument is the part of an IAM policy the rule reads. Statement, Action and Resource
// may each be a single value or a list.
type policyDocument struct {
	Statement oneOrMany[policyStatement]
}

type policyStatement struct {
	Effect   string
	Action   oneOrMany[string]
	Resource oneOrMany[string]
}

// allowsEverything reports whether the policy JSON has an Allow statement for "*" on "*".
// A policy that is not valid JSON is not proven to allow anything.
func allowsEverything(policy string) bool {
	var doc policyDocument
	if json.Unmarshal([]byte(policy), &doc) != nil {
		return false
	}
	for _, s := range doc.Statement {
		if s.Effect == "Allow" && slices.Contains(s.Action, "*") && slices.Contains(s.Resource, "*") {
			return true
		}
	}
	return false
}

// oneOrMany reads a JSON value that is either a single item or a list of items.
type oneOrMany[T any] []T

func (m *oneOrMany[T]) UnmarshalJSON(data []byte) error {
	var many []T
	if err := json.Unmarshal(data, &many); err == nil {
		*m = many
		return nil
	}
	var one T
	if err := json.Unmarshal(data, &one); err != nil {
		return err
	}
	*m = []T{one}
	return nil
}

// LambdaURLWithoutAuth requires that a Lambda function URL checks the caller's IAM identity.
type LambdaURLWithoutAuth struct{}

// ID of the rule.
func (LambdaURLWithoutAuth) ID() string { return "LAMBDA_URL_NO_AUTH" }

// Severity of the rule.
func (LambdaURLWithoutAuth) Severity() Severity { return SeverityHigh }

// Check reports authorization_type = "NONE".
func (rule LambdaURLWithoutAuth) Check(r Resource) []Violation {
	if r.Type != "aws_lambda_function_url" {
		return nil
	}
	if kind, _ := stringAttribute(r.Body, "authorization_type"); kind != "NONE" {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line, "anyone on the internet can call the function URL without signing in")}
}
