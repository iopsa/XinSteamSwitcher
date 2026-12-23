package app

import (
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type serviceInvariantFixture struct{}

func TestValidateServicesAcceptsConcreteInstances(t *testing.T) {
	services := []application.Service{
		application.NewService(&serviceInvariantFixture{}),
		application.NewService(&serviceInvariantFixture{}),
	}
	if err := ValidateServices(services); err != nil {
		t.Fatal(err)
	}
}

func TestValidateServicesRejectsNilInstance(t *testing.T) {
	err := ValidateServices([]application.Service{{}})
	if err == nil {
		t.Fatal("zero-value service was accepted")
	}
	if !strings.Contains(err.Error(), "index 0") {
		t.Fatalf("error %q does not identify the invalid service", err)
	}
}

func TestValidateServicesRejectsTypedNilInstance(t *testing.T) {
	var instance *serviceInvariantFixture
	err := ValidateServices([]application.Service{
		application.NewService(&serviceInvariantFixture{}),
		application.NewService(instance),
	})
	if err == nil {
		t.Fatal("typed-nil service was accepted")
	}
	if !strings.Contains(err.Error(), "index 1") || !strings.Contains(err.Error(), "*app.serviceInvariantFixture") {
		t.Fatalf("error %q does not identify the typed-nil service", err)
	}
}
