package domain

import "errors"

var ErrEntitlementConflict = errors.New(
	"entitlement source is revoked or conflicts with the original grant",
)
