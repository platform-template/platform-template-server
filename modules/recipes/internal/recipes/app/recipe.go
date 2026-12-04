package app

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	recipesevents "recipes/api/events"
	"recipes/internal/recipes/domain"
	"recipes/internal/recipes/infra/mysql"
)

func (s *Service) validateProducts(ctx context.Context, ingredients []domain.Ingredient) error {
	if s.catalog == nil {
		return errors.New("catalog client is not configured")
	}
	validationCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for _, ingredient := range ingredients {
		if err := s.catalog.ValidateProduct(validationCtx, ingredient.ProductID); err != nil {
			return fmt.Errorf("validate ingredient %s: %w", ingredient.ProductID, err)
		}
	}
	return nil
}

func (s *Service) CreateRecipe(ctx context.Context, ownerID uuid.UUID, data domain.RecipeData) (*domain.Recipe, error) {
	if ownerID == uuid.Nil() {
		return nil, domain.ErrInvalidRecipe
	}
	data.ID = uuid.New()
	data.Archived = false
	recipe, err := domain.NewRecipe(data)
	if err != nil {
		return nil, err
	}
	if err := s.validateProducts(ctx, recipe.Data().Ingredients); err != nil {
		return nil, err
	}
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		if err := p.Recipe(ctx).Create(recipe); err != nil {
			return err
		}
		if err := s.createOwner(ctx, p, data.ID, ownerID); err != nil {
			return err
		}
		if s.dispatcherFactory == nil {
			return errors.New("recipe event dispatcher is not configured")
		}
		return s.dispatch(ctx, &recipesevents.RecipeCreated{
			RecipeId: data.ID.String(), ActorId: ownerID.String(), Name: data.Name,
		})
	})
	if err != nil {
		return nil, fmt.Errorf("create recipe: %w", err)
	}
	return recipe, nil
}

func (s *Service) GetRecipe(ctx context.Context, ownerID, recipeID uuid.UUID) (*domain.Recipe, error) {
	var recipe *domain.Recipe
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		if err := requireRecipeAccess(ctx, p, ownerID, recipeID, domain.Viewer); err != nil {
			return err
		}
		var err error
		recipe, err = p.Recipe(ctx).GetByID(recipeID)
		if err != nil {
			return err
		}
		if recipe == nil || recipe.Data().Archived {
			return domain.ErrRecipeNotFound
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("get recipe: %w", err)
	}
	return recipe, nil
}

func (s *Service) ListRecipes(
	ctx context.Context,
	ownerID uuid.UUID,
	filter domain.RecipeFilter,
) ([]*domain.Recipe, error) {
	items, _, err := s.ListRecipesWithRoles(ctx, ownerID, filter)
	return items, err
}

func (s *Service) ListRecipesWithRoles(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.RecipeFilter,
) ([]*domain.Recipe, map[uuid.UUID]string, error) {
	if userID == uuid.Nil() || filter.Limit < 0 || filter.Limit > 100 || filter.Offset < 0 {
		return nil, nil, domain.ErrInvalidRecipe
	}
	if filter.Limit == 0 {
		filter.Limit = 20
	}
	roles := make(map[uuid.UUID]string)
	recipes := make([]*domain.Recipe, 0)
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		grants, err := p.Grant(ctx).ListByUser(userID)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(grants))
		for _, grant := range grants {
			ids = append(ids, grant.ResourceID())
			roles[grant.ResourceID()] = string(grant.Role())
		}
		if len(ids) == 0 {
			return nil
		}
		recipes, err = p.Recipe(ctx).ListByIDs(ids, filter)
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list recipes: %w", err)
	}
	return recipes, roles, nil
}

func (s *Service) ReviseRecipe(ctx context.Context, ownerID, recipeID uuid.UUID, data domain.RecipeData) error {
	data.ID, data.Archived = recipeID, false
	candidate, err := domain.NewRecipe(data)
	if err != nil {
		return err
	}
	allowed, err := s.Check(ctx, ownerID, recipeID, domain.Editor)
	if err != nil {
		return err
	}
	if !allowed {
		return domain.ErrRecipeNotFound
	}
	if err := s.validateProducts(ctx, candidate.Data().Ingredients); err != nil {
		return err
	}

	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		if err := requireRecipeAccess(ctx, p, ownerID, recipeID, domain.Editor); err != nil {
			return err
		}
		current, err := p.Recipe(ctx).GetByID(recipeID)
		if err != nil {
			return err
		}
		if current == nil || current.Data().Archived {
			return domain.ErrRecipeNotFound
		}
		if err := current.Revise(
			data.Name,
			data.Description,
			data.Instructions,
			data.Servings,
			data.Ingredients,
		); err != nil {
			return err
		}
		if err := p.Recipe(ctx).Update(current); err != nil {
			return err
		}
		if s.dispatcherFactory == nil {
			return errors.New("recipe event dispatcher is not configured")
		}
		return s.dispatch(ctx, &recipesevents.RecipeRevised{
			RecipeId: recipeID.String(), ActorId: ownerID.String(), Name: data.Name,
		})
	})
	if err != nil {
		return fmt.Errorf("revise recipe: %w", err)
	}
	return nil
}

func (s *Service) ArchiveRecipe(ctx context.Context, ownerID, recipeID uuid.UUID) error {
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		if err := requireRecipeAccess(ctx, p, ownerID, recipeID, domain.Editor); err != nil {
			return err
		}
		recipe, err := p.Recipe(ctx).GetByID(recipeID)
		if err != nil {
			return err
		}
		if recipe == nil {
			return domain.ErrRecipeNotFound
		}
		if !recipe.Archive() {
			return nil
		}
		if err := p.Recipe(ctx).Update(recipe); err != nil {
			if errors.Is(err, domain.ErrRecipeArchived) {
				return nil
			}
			return err
		}
		if s.dispatcherFactory == nil {
			return errors.New("recipe event dispatcher is not configured")
		}
		return s.dispatch(ctx, &recipesevents.RecipeArchived{
			RecipeId: recipeID.String(), ActorId: ownerID.String(),
		})
	})
	if err != nil {
		return fmt.Errorf("archive recipe: %w", err)
	}
	return nil
}

func requireRecipeAccess(
	ctx context.Context,
	p *mysql.RepositoryProvider,
	userID, recipeID uuid.UUID,
	role domain.Role,
) error {
	grants, err := lockMembers(ctx, p, recipeID)
	if errors.Is(err, domain.ErrAccessDenied) {
		return domain.ErrRecipeNotFound
	}
	if err != nil {
		return err
	}
	actor, _, _ := findGrants(grants, userID, uuid.Nil())
	if actor == nil || !actor.Role().Allows(role) {
		return domain.ErrRecipeNotFound
	}
	return nil
}
