package auth_test

import "slices"

func contains(s []string, v string) bool { return slices.Contains(s, v) }

func equal(a, b []string) bool { return slices.Equal(a, b) }

func equalInts(a, b []int) bool { return slices.Equal(a, b) }

func sorted(s []int) []int {
	c := slices.Clone(s)
	slices.Sort(c)
	return c
}
