package rbac

import (
	backofficev1 "github.com/borderless/backend/gen/go/backoffice/v1"
)

// Role sets used below.
var (
	everyone   = []Role{Support, Compliance, Finance, Admin}
	reviewers  = []Role{Compliance, Finance, Admin}
	compliance = []Role{Compliance, Admin}
	// operations are the people who chase a transfer that is not moving.
	operations = []Role{Support, Finance, Admin}
	finance    = []Role{Finance, Admin}
	freezers   = []Role{Support, Compliance, Admin}
)

// BackOffice is who may call each BackOfficeService RPC. For the
// maker-checker RPCs this is only the first gate: approval.Policy then
// decides, per kind of action, who may make and who may check it.
var BackOffice = Policy{
	backofficev1.BackOfficeService_WhoAmI_FullMethodName: {AnyStaff: true},

	// Reads of customer data: everyone with a role, every read audited.
	backofficev1.BackOfficeService_GetCustomer_FullMethodName:           {Roles: everyone},
	backofficev1.BackOfficeService_ListCustomerTransfers_FullMethodName: {Roles: everyone},
	backofficev1.BackOfficeService_GetTransfer_FullMethodName:           {Roles: everyone},
	backofficev1.BackOfficeService_ListCustomerNotes_FullMethodName:     {Roles: everyone},
	backofficev1.BackOfficeService_AddCustomerNote_FullMethodName:       {Roles: everyone},

	// Queues owned by one function.
	backofficev1.BackOfficeService_ListOpenHolds_FullMethodName:                {Roles: compliance},
	backofficev1.BackOfficeService_ListStuckTransfers_FullMethodName:           {Roles: operations},
	backofficev1.BackOfficeService_ListReconciliationExceptions_FullMethodName: {Roles: finance},
	backofficev1.BackOfficeService_RunSafeguardingCheck_FullMethodName:         {Roles: finance},

	// A safety action one person may take; undoing it needs two.
	backofficev1.BackOfficeService_FreezeAccount_FullMethodName: {Roles: freezers},

	// Maker-checker.
	backofficev1.BackOfficeService_CreateApproval_FullMethodName:         {Roles: everyone},
	backofficev1.BackOfficeService_GetApproval_FullMethodName:            {Roles: everyone},
	backofficev1.BackOfficeService_ListApprovals_FullMethodName:          {Roles: everyone},
	backofficev1.BackOfficeService_WithdrawApproval_FullMethodName:       {Roles: everyone},
	backofficev1.BackOfficeService_ApproveApproval_FullMethodName:        {Roles: reviewers},
	backofficev1.BackOfficeService_RejectApproval_FullMethodName:         {Roles: reviewers},
	backofficev1.BackOfficeService_RetryApprovalExecution_FullMethodName: {Roles: reviewers},
}
