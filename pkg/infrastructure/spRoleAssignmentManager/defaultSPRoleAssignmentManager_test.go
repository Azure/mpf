//     MIT License
//
//     Copyright (c) Microsoft Corporation.
//
//     Permission is hereby granted, free of charge, to any person obtaining a copy
//     of this software and associated documentation files (the "Software"), to deal
//     in the Software without restriction, including without limitation the rights
//     to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
//     copies of the Software, and to permit persons to whom the Software is
//     furnished to do so, subject to the following conditions:
//
//     The above copyright notice and this permission notice shall be included in all
//     copies or substantial portions of the Software.
//
//     THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
//     IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
//     FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
//     AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
//     LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
//     OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
//     SOFTWARE

package sproleassignmentmanager

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/Azure/mpf/pkg/domain"
	"github.com/stretchr/testify/assert"
)

// invalidActionErr builds the error createUpdateCustomRole returns when Azure
// rejects an action.
func invalidActionErr(action string) error {
	return fmt.Errorf(`InvalidActionOrNotAction: {"error":{"code":"InvalidActionOrNotAction","message":"'%s' does not match any of the actions supported by the providers."}}`, action)
}

// rejectingPut fakes the role definition PUT. Like Azure, it reports the
// first invalid action in the request, one per response. It records every
// request it gets.
type rejectingPut struct {
	invalid  []string
	requests [][]string
}

func (p *rejectingPut) put(_ string, _ domain.Role, permissions []string) error {
	p.requests = append(p.requests, slices.Clone(permissions))
	for _, perm := range permissions {
		if slices.Contains(p.invalid, perm) {
			return invalidActionErr(perm)
		}
	}
	return nil
}

func perms(prefix string, n int) []string {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf("Microsoft.%s/res%d/read", prefix, i))
	}
	return out
}

func TestCreateUpdateCustomRoleRemovesMoreInvalidActionsThanFive(t *testing.T) {
	valid := perms("Valid", 2)
	invalid := perms("Invalid", 7)
	fake := &rejectingPut{invalid: invalid}
	r := &SPRoleAssignmentManager{putRoleDefinition: fake.put}

	err, removed := r.CreateUpdateCustomRole("sub", domain.Role{RoleDefinitionName: "role"}, append(slices.Clone(invalid), valid...))

	assert.NoError(t, err)
	assert.Equal(t, invalid, removed)
	assert.Len(t, fake.requests, len(invalid)+1)
	assert.Equal(t, valid, fake.requests[len(fake.requests)-1], "last request should hold only the valid actions")
}

func TestCreateUpdateCustomRoleErrorsWhenRoleIsNeverWritten(t *testing.T) {
	tests := []struct {
		name string
		put  func(string, domain.Role, []string) error
	}{
		{
			// Azure keeps naming an action that is not in the request, so
			// filtering can never make progress.
			name: "rejected action not in request",
			put: func(string, domain.Role, []string) error {
				return invalidActionErr("Microsoft.Other/thing/read")
			},
		},
		{
			// Every request is rejected, even after all actions were removed.
			name: "every request rejected",
			put: func(_ string, _ domain.Role, permissions []string) error {
				if len(permissions) > 0 {
					return invalidActionErr(permissions[0])
				}
				return invalidActionErr("Microsoft.Other/thing/read")
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			r := &SPRoleAssignmentManager{putRoleDefinition: func(s string, role domain.Role, p []string) error {
				calls++
				return tc.put(s, role, p)
			}}

			err, _ := r.CreateUpdateCustomRole("sub", domain.Role{RoleDefinitionName: "role"}, perms("Invalid", 3))

			assert.ErrorContains(t, err, "InvalidActionOrNotAction", "error should wrap the last Azure error")
			assert.LessOrEqual(t, calls, 5)
		})
	}
}

func TestCreateUpdateCustomRoleReturnsOtherErrorsImmediately(t *testing.T) {
	calls := 0
	want := errors.New("AuthorizationFailed")
	r := &SPRoleAssignmentManager{putRoleDefinition: func(string, domain.Role, []string) error {
		calls++
		return want
	}}

	err, removed := r.CreateUpdateCustomRole("sub", domain.Role{}, perms("Valid", 2))

	assert.ErrorIs(t, err, want)
	assert.Empty(t, removed)
	assert.Equal(t, 1, calls)
}

func TestCreateUpdateCustomRoleSucceedsFirstTry(t *testing.T) {
	fake := &rejectingPut{}
	r := &SPRoleAssignmentManager{putRoleDefinition: fake.put}

	err, removed := r.CreateUpdateCustomRole("sub", domain.Role{}, perms("Valid", 3))

	assert.NoError(t, err)
	assert.Empty(t, removed)
	assert.Len(t, fake.requests, 1)
}
