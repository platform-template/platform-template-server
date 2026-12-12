package domain

import (
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
)

func TestPlanAccessSnapshotRequiresAuthorizerToBeOwner(t *testing.T) {
	authorizer, editor := uuid.New(), uuid.New()
	base := PlanAccessSnapshot{
		PlanID:       uuid.New(),
		Version:      1,
		AuthorizerID: authorizer,
		Members: []PlanAccessMember{
			{
				UserID: authorizer,
				Role:   Owner,
			},
			{
				UserID: editor,
				Role:   Editor,
			},
		},
	}
	require.NoError(t, base.Validate())

	missing := base
	missing.Members = []PlanAccessMember{
		{
			UserID: editor,
			Role:   Editor,
		},
	}
	require.ErrorIs(t, missing.Validate(), ErrInvalidGrant)

	notOwner := base
	notOwner.Members = []PlanAccessMember{
		{
			UserID: authorizer,
			Role:   Editor,
		},
	}
	require.ErrorIs(t, notOwner.Validate(), ErrInvalidGrant)
}
