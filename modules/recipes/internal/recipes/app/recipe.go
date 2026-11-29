package app

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	sharedaccess "github.com/distributed-programming-2026/lib/access"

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
		if err := p.RecipeOwnership(ctx).Create(data.ID, ownerID); err != nil {
			return err
		}
		if s.dispatcherFactory == nil {
			return errors.New("recipe event dispatcher is not configured")
		}
		if err := s.requestOwnerRegistration(ctx, data.ID, ownerID); err != nil {
			return err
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
	if err := s.checkRecipeAccess(ctx, ownerID, recipeID, false); err != nil {
		return nil, err
	}
	var recipe *domain.Recipe
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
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
	ownerID uuid.UUID,
	filter domain.RecipeFilter,
) ([]*domain.Recipe, sharedaccess.ResourceRoles, error) {
	if ownerID == uuid.Nil() || filter.Limit < 0 || filter.Limit > 100 || filter.Offset < 0 {
		return nil, nil, domain.ErrInvalidRecipe
	}
	if filter.Limit == 0 {
		filter.Limit = 20
	}
	var roles sharedaccess.ResourceRoles
	if s.access != nil {
		var err error
		roles, err = s.access.ListRecipes(ctx, ownerID)
		if err != nil {
			return nil, nil, fmt.Errorf("list recipe access: %w", err)
		}
	}
	var recipes []*domain.Recipe
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
		var err error
		if s.access != nil {
			recipes, err = p.Recipe(ctx).ListByIDs(roles.IDs(), filter)
		} else {
			recipes, err = p.Recipe(ctx).ListByOwner(ownerID, filter)
		}
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list recipes: %w", err)
	}
	if s.access == nil {
		roles = make(sharedaccess.ResourceRoles, len(recipes))
		for _, recipe := range recipes {
			roles[recipe.Data().ID] = "owner"
		}
	}
	return recipes, roles, nil
}

func (s *Service) ReviseRecipe(ctx context.Context, ownerID, recipeID uuid.UUID, data domain.RecipeData) error {
	data.ID, data.Archived = recipeID, false
	candidate, err := domain.NewRecipe(data)
	if err != nil {
		return err
	}
	if err := s.validateProducts(ctx, candidate.Data().Ingredients); err != nil {
		return err
	}
	if err := s.checkRecipeAccess(ctx, ownerID, recipeID, true); err != nil {
		return err
	}
	err = s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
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
	if err := s.checkRecipeAccess(ctx, ownerID, recipeID, true); err != nil {
		return err
	}
	err := s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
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

func (s *Service) checkRecipeAccess(ctx context.Context, userID, recipeID uuid.UUID, edit bool) error {
	if userID == uuid.Nil() || recipeID == uuid.Nil() {
		return domain.ErrRecipeNotFound
	}
	if s.access == nil {
		// Local ownership is only used by services constructed without Access
		// (legacy persistence tests). Runtime always configures Access.
		return s.unit.ExecuteWithRepositoryProvider(ctx, func(p *mysql.RepositoryProvider) error {
			allowed, err := p.RecipeOwnership(ctx).IsOwner(recipeID, userID)
			if err != nil {
				return err
			}
			if !allowed {
				return domain.ErrRecipeNotFound
			}
			return nil
		})
	}
	var (
		allowed bool
		err     error
	)
	if edit {
		allowed, err = s.access.CanEditRecipe(ctx, userID, recipeID)
	} else {
		allowed, err = s.access.CanViewRecipe(ctx, userID, recipeID)
	}
	if err != nil {
		return fmt.Errorf("check recipe access: %w", err)
	}
	if !allowed {
		return domain.ErrRecipeNotFound
	}
	return nil
}
