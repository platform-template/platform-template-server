package public

import (
	"context"
	"errors"
	"uuid"

	openapitypes "github.com/oapi-codegen/runtime/types"

	publicapi "inventory/api/server/publicapi"
	"inventory/internal/inventory/domain"
)

func (h handler) ListMembers(
	ctx context.Context,
	req publicapi.ListMembersRequestObject,
) (publicapi.ListMembersResponseObject, error) {
	actorID, ok := ctx.Value(userIDKey{}).(uuid.UUID)
	if !ok || actorID == uuid.Nil() {
		return publicapi.ListMembers401Response{}, nil
	}
	resource, err := parseResource(uuid.UUID(req.InventoryId))
	if err != nil {
		return publicapi.ListMembers400Response{}, nil
	}
	grants, err := h.svc.ListMembers(ctx, actorID, resource)
	if errors.Is(err, domain.ErrAccessDenied) {
		return publicapi.ListMembers403Response{}, nil
	}
	if err != nil {
		return publicapi.ListMembers500Response{}, nil
	}
	response := publicapi.ListMembers200JSONResponse{
		Members: make([]publicapi.Member, 0, len(grants)),
	}
	for _, grant := range grants {
		response.Members = append(response.Members, memberResponse(grant))
	}
	return response, nil
}

func (h handler) GrantMember(
	ctx context.Context,
	req publicapi.GrantMemberRequestObject,
) (publicapi.GrantMemberResponseObject, error) {
	if req.Body == nil {
		return publicapi.GrantMember400Response{}, nil
	}
	actorID, ok := ctx.Value(userIDKey{}).(uuid.UUID)
	if !ok || actorID == uuid.Nil() {
		return publicapi.GrantMember401Response{}, nil
	}
	resource, role, err := parseResourceAndRole(
		uuid.UUID(req.InventoryId),
		string(req.Body.Role),
	)
	if err != nil {
		return publicapi.GrantMember400Response{}, nil
	}
	if err := h.svc.Grant(ctx, actorID, resource, uuid.UUID(req.Body.UserId), role); err != nil {
		return grantOperationError(err), nil
	}
	return publicapi.GrantMember204Response{}, nil
}

func (h handler) ChangeMemberRole(
	ctx context.Context,
	req publicapi.ChangeMemberRoleRequestObject,
) (publicapi.ChangeMemberRoleResponseObject, error) {
	if req.Body == nil {
		return publicapi.ChangeMemberRole400Response{}, nil
	}
	actorID, ok := ctx.Value(userIDKey{}).(uuid.UUID)
	if !ok || actorID == uuid.Nil() {
		return publicapi.ChangeMemberRole401Response{}, nil
	}
	resource, role, err := parseResourceAndRole(
		uuid.UUID(req.InventoryId),
		string(req.Body.Role),
	)
	if err != nil {
		return publicapi.ChangeMemberRole400Response{}, nil
	}
	if err := h.svc.Grant(ctx, actorID, resource, uuid.UUID(req.UserId), role); err != nil {
		return changeOperationError(err), nil
	}
	return publicapi.ChangeMemberRole204Response{}, nil
}

func (h handler) RevokeMember(
	ctx context.Context,
	req publicapi.RevokeMemberRequestObject,
) (publicapi.RevokeMemberResponseObject, error) {
	actorID, ok := ctx.Value(userIDKey{}).(uuid.UUID)
	if !ok || actorID == uuid.Nil() {
		return publicapi.RevokeMember401Response{}, nil
	}
	resource, err := parseResource(uuid.UUID(req.InventoryId))
	if err != nil {
		return publicapi.RevokeMember400Response{}, nil
	}
	if err := h.svc.Revoke(ctx, actorID, resource, uuid.UUID(req.UserId)); err != nil {
		return revokeOperationError(err), nil
	}
	return publicapi.RevokeMember204Response{}, nil
}

func parseResourceAndRole(resourceID uuid.UUID, rawRole string) (uuid.UUID, domain.Role, error) {
	resource, err := parseResource(resourceID)
	if err != nil {
		return uuid.Nil(), "", err
	}
	role, err := domain.NewRole(rawRole)
	return resource, role, err
}

func parseResource(resourceID uuid.UUID) (uuid.UUID, error) {
	if resourceID == uuid.Nil() {
		return uuid.Nil(), domain.ErrInvalidGrant
	}
	return resourceID, nil
}

func grantOperationError(err error) publicapi.GrantMemberResponseObject {
	if isAccessError(err) {
		return publicapi.GrantMember403Response{}
	}
	if isValidationError(err) {
		return publicapi.GrantMember400Response{}
	}
	return publicapi.GrantMember500Response{}
}

func changeOperationError(err error) publicapi.ChangeMemberRoleResponseObject {
	if isAccessError(err) {
		return publicapi.ChangeMemberRole403Response{}
	}
	if isValidationError(err) {
		return publicapi.ChangeMemberRole400Response{}
	}
	return publicapi.ChangeMemberRole500Response{}
}

func revokeOperationError(err error) publicapi.RevokeMemberResponseObject {
	if isAccessError(err) {
		return publicapi.RevokeMember403Response{}
	}
	if isValidationError(err) {
		return publicapi.RevokeMember400Response{}
	}
	return publicapi.RevokeMember500Response{}
}

func isAccessError(err error) bool {
	return errors.Is(err, domain.ErrAccessDenied) ||
		errors.Is(err, domain.ErrInheritedGrant) ||
		errors.Is(err, domain.ErrLastOwner) ||
		errors.Is(err, domain.ErrSelfRoleChange)
}

func isValidationError(err error) bool {
	return errors.Is(err, domain.ErrInvalidGrant) ||
		errors.Is(err, domain.ErrInvalidRole)
}

func memberResponse(grant *domain.Grant) publicapi.Member {
	return publicapi.Member{
		UserId:    openapitypes.UUID(grant.UserID()),
		Role:      publicapi.MemberRole(grant.Role()),
		GrantedBy: openapitypes.UUID(grant.GrantedBy()),
		GrantedAt: grant.GrantedAt(),
	}
}
