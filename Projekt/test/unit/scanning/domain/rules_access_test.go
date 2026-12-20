package domain_test

import (
	"testing"

	"iacscanner/internal/scanning/domain"
)

// --- IAM_ADMIN_POLICY ---

func policy(json string) attrs { return attrs{"policy": domain.String(json)} }

func TestPolicyAllowingEverythingIsViolation(t *testing.T) {
	rule := domain.AdminIAMPolicy{}
	admin := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"*","Resource":"*"}]}`
	for _, typ := range []string{"aws_iam_policy", "aws_iam_role_policy", "aws_iam_user_policy", "aws_iam_group_policy"} {
		expectViolation(t, rule, resource(typ, policy(admin)), 7)
	}
	// A single statement object and lists of actions and resources.
	expectViolation(t, rule, resource("aws_iam_policy", policy(
		`{"Statement":{"Effect":"Allow","Action":["s3:GetObject","*"],"Resource":["*"]}}`)), 7)
}

func TestLimitedDeniedOrUnknownPolicyIsNoViolation(t *testing.T) {
	rule := domain.AdminIAMPolicy{}
	expectNoViolation(t, rule, resource("aws_iam_policy", policy(
		`{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}`)))
	expectNoViolation(t, rule, resource("aws_iam_policy", policy(
		`{"Statement":[{"Effect":"Allow","Action":"*","Resource":"arn:aws:s3:::logs/*"}]}`)))
	expectNoViolation(t, rule, resource("aws_iam_policy", policy(
		`{"Statement":[{"Effect":"Deny","Action":"*","Resource":"*"}]}`)))
	expectNoViolation(t, rule, resource("aws_iam_policy", policy(`not json`)))
	// jsonencode(...) is a function call, so the parser gives Unknown.
	expectNoViolation(t, rule, resource("aws_iam_policy", attrs{"policy": domain.Unknown}))
}

// --- LAMBDA_URL_NO_AUTH ---

func TestFunctionURLWithoutAuthIsViolation(t *testing.T) {
	expectViolation(t, domain.LambdaURLWithoutAuth{},
		resource("aws_lambda_function_url", attrs{"authorization_type": domain.String("NONE")}), 7)
}

func TestFunctionURLWithIAMOrUnknownAuthIsNoViolation(t *testing.T) {
	rule := domain.LambdaURLWithoutAuth{}
	expectNoViolation(t, rule, resource("aws_lambda_function_url", attrs{"authorization_type": domain.String("AWS_IAM")}))
	expectNoViolation(t, rule, resource("aws_lambda_function_url", attrs{"authorization_type": domain.Unknown}))
}
