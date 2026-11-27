package domain

import (
	"database/sql/driver"
	"fmt"
)

type ActorType struct{ name string }

func (a ActorType) String() string { return a.name }

// Value implements the driver.Valuer interface so the enum can be stored as text.
func (a ActorType) Value() (driver.Value, error) {
	return a.name, nil
}

// Scan implements the sql.Scanner interface so the enum can be read from text.
func (a *ActorType) Scan(value any) error {
	if value == nil {
		*a = ActorType{}
		return nil
	}
	switch v := value.(type) {
	case string:
		a.name = v
	case []byte:
		a.name = string(v)
	default:
		return fmt.Errorf("unsupported type for ActorType: %T", value)
	}
	return nil
}

var (
	ActorTypeStaff  ActorType = ActorType{"staff"}
	ActorTypeSystem ActorType = ActorType{"system"}
)
