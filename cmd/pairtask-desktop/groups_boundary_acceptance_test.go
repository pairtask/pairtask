package main

import (
	"strings"
	"testing"
)

func TestGroupsOnlyOneCompleteRequest(t *testing.T) {
	const list = `{"op":"list","space":"team"}`
	boundary := list + strings.Repeat(" ", maxGroupsRequest-len(list))
	if _, err := readGroupsRequest(strings.NewReader(boundary)); err != nil {
		t.Fatal(err)
	}
	for label, input := range map[string]string{
		"closing bracket":           list + "]",
		"closing brace":             list + "}",
		"second object after limit": boundary + list,
		"one extra byte":            boundary + " ",
		"null":                      "null",
	} {
		t.Run(label, func(t *testing.T) {
			if _, err := readGroupsRequest(strings.NewReader(input)); err == nil {
				t.Error("accepted invalid request")
			}
		})
	}
}
