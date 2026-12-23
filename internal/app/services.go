package app

import (
	"fmt"
	"reflect"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// ValidateServices rejects nil and typed-nil service instances, which Wails
// would otherwise register and fail on later, far from the cause.
func ValidateServices(services []application.Service) error {
	for i, service := range services {
		instance := service.Instance()
		if instance == nil {
			return fmt.Errorf("invalid Wails service at index %d: nil instance", i)
		}

		value := reflect.ValueOf(instance)
		switch value.Kind() {
		case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
			if value.IsNil() {
				return fmt.Errorf("invalid Wails service at index %d: typed-nil instance (%T)", i, instance)
			}
		}
	}
	return nil
}
