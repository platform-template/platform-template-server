package public

import (
	"context"
	"errors"

	"uuid"

	publicapi "access/api/server/publicapi"
	"access/internal/access/app"
	"access/internal/access/domain"
	sessiongrpc "access/internal/access/infra/grpc/session"
)

var errAuthentication = errors.New("authentication failed")

type sessionResolver interface {
	Resolve(context.Context, string) (uuid.UUID, error)
}

type service interface {
	Echo(context.Context, string) (uuid.UUID, error)
	Grant(context.Context, uuid.UUID, app.ResourceAccess) error
	Revoke(context.Context, uuid.UUID, domain.Resource, uuid.UUID) error
	ListResources(context.Context, uuid.UUID, domain.ResourceType) ([]*domain.Grant, error)
	ListMembers(context.Context, uuid.UUID, domain.Resource) ([]*domain.Grant, error)
}

func NewHandler(svc service, sessions sessionResolver) publicapi.StrictServerInterface {
	return &handler{
		svc:      svc,
		sessions: sessions,
	}
}

type handler struct {
	svc      service
	sessions sessionResolver
}

func (h handler) ListResources(
	ctx context.Context,
	req publicapi.ListResourcesRequestObject,
) (publicapi.ListResourcesResponseObject, error) {
	actorID, err := h.actor(ctx)
	if err != nil {
		return listResourcesAuthenticationError(err), nil
	}
	resourceType, err := domain.NewResourceType(req.ResourceType)
	if err != nil {
		return publicapi.ListResources400Response{}, nil
	}
	grants, err := h.svc.ListResources(ctx, actorID, resourceType)
	if err != nil {
		return publicapi.ListResources500Response{}, nil
	}
	response := publicapi.ListResources200JSONResponse{
		Resources: make([]publicapi.Resource, 0, len(grants)),
	}
	for _, grant := range grants {
		response.Resources = append(response.Resources, resourceResponse(grant))
	}
	return response, nil
}

func (h handler) ListMembers(
	ctx context.Context,
	req publicapi.ListMembersRequestObject,
) (publicapi.ListMembersResponseObject, error) {
	actorID, err := h.actor(ctx)
	if err != nil {
		return listMembersAuthenticationError(err), nil
	}
	resource, err := parseResource(req.ResourceType, uuid.UUID(req.ResourceId))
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
	actorID, err := h.actor(ctx)
	if err != nil {
		return grantAuthenticationError(err), nil
	}
	resource, role, err := parseResourceAndRole(
		req.ResourceType,
		uuid.UUID(req.ResourceId),
		string(req.Body.Role),
	)
	if err != nil {
		return publicapi.GrantMember400Response{}, nil
	}
	if err := h.svc.Grant(ctx, actorID, app.ResourceAccess{
		Resource: resource,
		UserID:   uuid.UUID(req.Body.UserId),
		Role:     role,
	}); err != nil {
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
	actorID, err := h.actor(ctx)
	if err != nil {
		return changeAuthenticationError(err), nil
	}
	resource, role, err := parseResourceAndRole(
		req.ResourceType,
		uuid.UUID(req.ResourceId),
		string(req.Body.Role),
	)
	if err != nil {
		return publicapi.ChangeMemberRole400Response{}, nil
	}
	if err := h.svc.Grant(ctx, actorID, app.ResourceAccess{
		Resource: resource,
		UserID:   uuid.UUID(req.UserId),
		Role:     role,
	}); err != nil {
		return changeOperationError(err), nil
	}
	return publicapi.ChangeMemberRole204Response{}, nil
}

func (h handler) RevokeMember(
	ctx context.Context,
	req publicapi.RevokeMemberRequestObject,
) (publicapi.RevokeMemberResponseObject, error) {
	actorID, err := h.actor(ctx)
	if err != nil {
		return revokeAuthenticationError(err), nil
	}
	resource, err := parseResource(req.ResourceType, uuid.UUID(req.ResourceId))
	if err != nil {
		return publicapi.RevokeMember400Response{}, nil
	}
	if err := h.svc.Revoke(ctx, actorID, resource, uuid.UUID(req.UserId)); err != nil {
		return revokeOperationError(err), nil
	}
	return publicapi.RevokeMember204Response{}, nil
}

func (h handler) actor(ctx context.Context) (uuid.UUID, error) {
	token, _ := ctx.Value(sessionTokenKey{}).(string)
	if token == "" {
		return uuid.Nil(), errAuthentication
	}
	userID, err := h.sessions.Resolve(ctx, token)
	if errors.Is(err, sessiongrpc.ErrInvalidSession) {
		return uuid.Nil(), errAuthentication
	}
	return userID, err
}

func parseResourceAndRole(rawType string, resourceID uuid.UUID, rawRole string) (domain.Resource, domain.Role, error) {
	resource, err := parseResource(rawType, resourceID)
	if err != nil {
		return domain.Resource{}, "", err
	}
	role, err := domain.NewRole(rawRole)
	if err != nil {
		return domain.Resource{}, "", err
	}
	return resource, role, nil
}

func parseResource(rawType string, resourceID uuid.UUID) (domain.Resource, error) {
	resourceType, err := domain.NewResourceType(rawType)
	if err != nil {
		return domain.Resource{}, err
	}
	return domain.NewResource(resourceType, resourceID)
}

func grantAuthenticationError(err error) publicapi.GrantMemberResponseObject {
	if errors.Is(err, errAuthentication) {
		return publicapi.GrantMember401Response{}
	}
	return publicapi.GrantMember403Response{}
}

func changeAuthenticationError(err error) publicapi.ChangeMemberRoleResponseObject {
	if errors.Is(err, errAuthentication) {
		return publicapi.ChangeMemberRole401Response{}
	}
	return publicapi.ChangeMemberRole403Response{}
}

func revokeAuthenticationError(err error) publicapi.RevokeMemberResponseObject {
	if errors.Is(err, errAuthentication) {
		return publicapi.RevokeMember401Response{}
	}
	return publicapi.RevokeMember403Response{}
}

func listResourcesAuthenticationError(err error) publicapi.ListResourcesResponseObject {
	if errors.Is(err, errAuthentication) {
		return publicapi.ListResources401Response{}
	}
	return publicapi.ListResources500Response{}
}

func listMembersAuthenticationError(err error) publicapi.ListMembersResponseObject {
	if errors.Is(err, errAuthentication) {
		return publicapi.ListMembers401Response{}
	}
	return publicapi.ListMembers500Response{}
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
		errors.Is(err, domain.ErrLastOwner) ||
		errors.Is(err, domain.ErrSelfRoleChange)
}

func isValidationError(err error) bool {
	return errors.Is(err, domain.ErrInvalidGrant) ||
		errors.Is(err, domain.ErrInvalidResourceID) ||
		errors.Is(err, domain.ErrInvalidResourceType) ||
		errors.Is(err, domain.ErrInvalidRole)
}

func memberResponse(grant *domain.Grant) publicapi.Member {
	return publicapi.Member{
		UserId:    publicapi.UserId(grant.UserID()),
		Role:      publicapi.MemberRole(grant.Role()),
		GrantedBy: publicapi.UserId(grant.GrantedBy()),
		GrantedAt: grant.GrantedAt(),
	}
}

func resourceResponse(grant *domain.Grant) publicapi.Resource {
	return publicapi.Resource{
		ResourceId: publicapi.ResourceId(grant.Resource().ID),
		Role:       publicapi.ResourceRole(grant.Role()),
		GrantedBy:  publicapi.UserId(grant.GrantedBy()),
		GrantedAt:  grant.GrantedAt(),
	}
}

func (h handler) Echo(ctx context.Context, req publicapi.EchoRequestObject) (publicapi.EchoResponseObject, error) {
	id, err := h.svc.Echo(ctx, req.Body.Body)
	if err != nil {
		return nil, err
	}

	return publicapi.Echo200JSONResponse{
		OperationID: id.String(),
	}, nil
}
