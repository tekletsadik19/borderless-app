package rbac

import (
	"errors"
	"strings"
	"testing"

	backofficev1 "github.com/borderless/backend/gen/go/backoffice/v1"
)

// Every RPC must have a rule: a missing one is denied in production, but
// it should be a conscious decision, so this test fails until it is made.
func TestBackOffice_EveryMethodHasARule(t *testing.T) {
	for _, m := range backofficev1.BackOfficeService_ServiceDesc.Methods {
		full := "/" + backofficev1.BackOfficeService_ServiceDesc.ServiceName + "/" + m.MethodName
		if _, ok := BackOffice[full]; !ok {
			t.Errorf("no rbac rule for %s", full)
		}
	}
	if len(BackOffice) != len(backofficev1.BackOfficeService_ServiceDesc.Methods) {
		t.Errorf("policy has %d rules for %d methods: a rule names a method that does not exist", len(BackOffice), len(backofficev1.BackOfficeService_ServiceDesc.Methods))
	}
}

// The permission matrix, written out: method -> which single-role staff
// may call it ("" is a staff member with no role at all).
func TestBackOffice_PermissionMatrix(t *testing.T) {
	const (
		S = "support"
		C = "compliance"
		F = "finance"
		A = "admin"
		N = "" // no role
	)
	matrix := map[string][]string{
		"WhoAmI":                       {S, C, F, A, N},
		"GetCustomer":                  {S, C, F, A},
		"ListCustomerTransfers":        {S, C, F, A},
		"GetTransfer":                  {S, C, F, A},
		"ListCustomerNotes":            {S, C, F, A},
		"AddCustomerNote":              {S, C, F, A},
		"ListOpenHolds":                {C, A},
		"ListStuckTransfers":           {S, F, A},
		"ListReconciliationExceptions": {F, A},
		"RunSafeguardingCheck":         {F, A},
		"FreezeAccount":                {S, C, A},
		"CreateApproval":               {S, C, F, A},
		"GetApproval":                  {S, C, F, A},
		"ListApprovals":                {S, C, F, A},
		"WithdrawApproval":             {S, C, F, A},
		"ApproveApproval":              {C, F, A},
		"RejectApproval":               {C, F, A},
		"RetryApprovalExecution":       {C, F, A},
	}
	if len(matrix) != len(backofficev1.BackOfficeService_ServiceDesc.Methods) {
		t.Fatalf("matrix covers %d methods, service has %d", len(matrix), len(backofficev1.BackOfficeService_ServiceDesc.Methods))
	}
	for method, allowed := range matrix {
		full := "/borderless.backoffice.v1.BackOfficeService/" + method
		for _, who := range []string{S, C, F, A, N} {
			var roles []Role
			if who != N {
				roles = []Role{Role(who)}
			}
			want := false
			for _, a := range allowed {
				if a == who {
					want = true
				}
			}
			err := BackOffice.Authorize(full, roles)
			if got := err == nil; got != want {
				t.Errorf("%s as %q: allowed=%v, want %v", method, who, got, want)
			}
			if err != nil && !errors.Is(err, ErrDenied) {
				t.Errorf("%s as %q: error %v is not ErrDenied", method, who, err)
			}
		}
	}
}

func TestPolicy_DeniesByDefault(t *testing.T) {
	if err := BackOffice.Authorize("/borderless.backoffice.v1.BackOfficeService/DropDatabase", AllRoles); !errors.Is(err, ErrDenied) {
		t.Fatalf("unknown method must be denied, got %v", err)
	}
	if err := (Policy{"/x/Y": {Roles: []Role{Finance}}}).Authorize("/x/Y", []Role{"superuser"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("unknown role must not pass, got %v", err)
	}
}

func TestParseDirectory(t *testing.T) {
	d, err := ParseDirectory([]byte(`{"staff": {"Amina@Borderless.example": ["support", "support"], "dawit@borderless.example": ["finance", "compliance"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Roles("amina@borderless.example"); len(got) != 1 || got[0] != Support {
		t.Errorf("case-insensitive lookup and dedup: got %v", got)
	}
	if got := d.Roles("  DAWIT@borderless.example "); len(got) != 2 {
		t.Errorf("got %v", got)
	}
	if got := d.Roles("stranger@borderless.example"); len(got) != 0 {
		t.Errorf("unknown staff must hold no roles, got %v", got)
	}
	if d.Len() != 2 {
		t.Errorf("len %d", d.Len())
	}
}

func TestParseDirectory_RejectsAnythingDoubtful(t *testing.T) {
	for name, in := range map[string]string{
		"unknown role":     `{"staff": {"a@b.example": ["root"]}}`,
		"no roles":         `{"staff": {"a@b.example": []}}`,
		"not an address":   `{"staff": {"not-an-email": ["support"]}}`,
		"display name":     `{"staff": {"Amina <a@b.example>": ["support"]}}`,
		"listed twice":     `{"staff": {"a@b.example": ["support"], "A@b.example": ["admin"]}}`,
		"unknown key":      `{"staff": {}, "groups": {}}`,
		"not json":         `staff: {}`,
		"trailing content": `{"staff": {}} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseDirectory([]byte(in)); err == nil || !strings.HasPrefix(err.Error(), "rbac:") {
				t.Fatalf("want an rbac error, got %v", err)
			}
		})
	}
}

func TestParseDirectory_EmptyIsValidAndGrantsNothing(t *testing.T) {
	d, err := ParseDirectory([]byte(`{"staff": {}}`))
	if err != nil || d.Len() != 0 {
		t.Fatalf("d=%v err=%v", d, err)
	}
}
