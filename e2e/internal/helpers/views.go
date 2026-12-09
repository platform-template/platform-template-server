package helpers

import "time"

type Identifier struct {
	ID string
}

type InventoryView struct {
	ID   string
	Name string
}

type ResourceView struct {
	ID   string
	Name string
	Role string
}

type InventoryListView struct {
	Inventories []ResourceView
}

type RecipeListView struct {
	Recipes []ResourceView
}

type MealPlanView struct {
	ID   string
	Name string
}

type MealPlanListView struct {
	Plans []MealPlanView
}

type CalendarItemView struct {
	ID          string
	PlanID      string
	Kind        string
	ScheduledAt time.Time
	State       string
}

type CalendarView struct {
	Items []CalendarItemView
}

type ShoppingListView struct {
	Lists []ResourceView
}

type StockView struct {
	Quantity         int64
	ReservedQuantity int64
	Available        int64
}

type StockDetailsView struct {
	ProductID string
	Exists    bool
	StockView
}

type StockListView struct {
	Stocks []StockDetailsView
}

type MealView struct {
	ID          string
	Revision    string
	State       string
	Allocations []AllocationView
	Shortages   []struct {
		ProductID string
		Quantity  int64
	}
}

type AllocationView struct {
	InventoryID string
	ProductID   string
	Quantity    int64
}

type PurchaseView struct {
	OperationID string
	Quantity    int64
	Status      string
}

type PurchaseHistoryView struct {
	Purchases []PurchaseView
}

type DemandView struct {
	ID        string
	ProductID string
	Automatic bool
	Required  int64
	Remaining *int64
	Purchased int64
	Pending   int64
	Cancelled bool
}

type DemandList struct {
	Demands []DemandView
}

const BootstrapPath = "/bff/api/public/v1/bootstrap"

type BootstrapView struct {
	UserID        string
	Authenticated bool
	Modules       []string
	Superuser     bool
}

const NotificationsPath = "/notifications/api/public/v1/notifications"

type NotificationView struct {
	ID   string
	Kind string
}

type NotificationList struct {
	Notifications []NotificationView
}

type PermissionView struct {
	Superuser bool
	Grants    []struct {
		ModuleKey string `json:"module_key"`
		Sources   []struct {
			Kind      string
			SourceID  *string `json:"source_id"`
			GrantedBy *string `json:"granted_by"`
			ExpiresAt *string `json:"expires_at"`
		}
	}
}

type MealState struct {
	State string
}

type Shortage struct {
	ProductID string
	Quantity  int64
}

type MealAvailability struct {
	State     string
	Shortages []Shortage
}

const HomePath = "/bff/api/public/v1/home"

type HomeView struct {
	Bootstrap BootstrapView
	Profile   struct {
		UserID     string
		FirstName  string
		LastName   string
		MiddleName string
		Login      string
		Email      string
	}
	UnreadCount         int64
	UnavailableSections []string
}
