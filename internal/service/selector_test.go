package service

import (
	"math"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

func TestRejectMalformedRemoval(t *testing.T) {
	app := openSuiteApp(t, memoryConfig)
	ctx := t.Context()
	devices := app.Services().Devices
	const name = "СП3-33"
	mustUpsert(t, devices, DeviceInput{
		Name:     name,
		Sections: []SectionInput{section("dimensions", pvExact("massMax", 2))},
		Variants: &[]VariantInput{{Label: "A", Sections: []SectionInput{
			section("ratings", pvExact("Pnom", 1)),
		}}},
	})
	badSection := pvExact("Pnom", 1)
	badSection.Section = "dimensions"
	for _, tc := range []struct {
		name  string
		input DeviceInput
	}{
		{"секция значения", DeviceInput{SectionsRemove: []SectionInput{
			section("dimensions", catalog.ParameterValue{Parameter: "massMax", Section: "ratings"}),
		}}},
		{"секция добавляемого значения", DeviceInput{SectionsAdd: []SectionInput{section("ratings", badSection)}}},
		{"секция исполнения", DeviceInput{VariantsUpdate: []VariantUpdate{{
			Label: "A", Sections: []SectionInput{section("ratings", badSection)},
		}}}},
		{"значение условия", DeviceInput{SectionsRemove: []SectionInput{
			section("dimensions", catalog.ParameterValue{Parameter: "massMax", Conditions: []catalog.ConditionValue{cond("temp", math.NaN())}}),
		}}},
		{"пустой expect", DeviceInput{VariantsRemove: []VariantSelector{{Label: "A", Expect: []catalog.ParameterValue{}}}}},
		{"секция expect", DeviceInput{VariantsRemove: []VariantSelector{{Label: "A", Expect: []catalog.ParameterValue{badSection}}}}},
		{"значение expect", DeviceInput{VariantsRemove: []VariantSelector{{Label: "A", Expect: []catalog.ParameterValue{pvExact("Pnom", math.Inf(1))}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := tc.input
			in.Name = name
			in.ManufacturersAdd = []string{"X"}
			_, err := devices.Upsert(ctx, in)
			if de, ok := domain.AsError(err); !ok || de.Code != domain.CodeValidationFailed {
				t.Fatalf("неверный селектор, получено %v", err)
			}
			card, ok, err := devices.Get(ctx, domain.KindResistor, name)
			if err != nil || !ok || card.Version != 1 || len(card.Variants) != 1 || len(card.Groups) != 1 || len(card.Manufacturers) != 0 {
				t.Fatalf("карточка после отказа %+v, %v", card, err)
			}
		})
	}
}
