package presentation_test

import (
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/presentation"
)

// Оба транспорта используют один снимок. Подпись enum-значения
// при отсутствии перевода не должна дублировать сам код.
func TestNames(t *testing.T) {
	snap := &catalog.Snapshot{Names: []catalog.NameRow{
		{Entity: catalog.NameUnits, Code: "V", Field: catalog.NameField, Lang: "en", Text: "volt"},
		{Entity: catalog.NameUnits, Code: "V", Field: catalog.SymbolField, Lang: "ru", Text: "В"},
		{Entity: catalog.NameAttributes, Code: "finish", Value: "matte", Field: catalog.NameField, Lang: "en", Text: "matte finish"},
	}}
	for _, tc := range []struct {
		lang   i18n.Language
		symbol string
	}{
		{lang: i18n.Ru, symbol: "В"},
		{lang: i18n.En, symbol: "V"},
	} {
		t.Run(tc.lang.String(), func(t *testing.T) {
			nm := presentation.Names{Snapshot: snap, Lang: tc.lang}
			if got := nm.UnitName("V"); got != "volt" {
				t.Errorf("название единицы: %q", got)
			}
			if got := nm.UnitSymbol("V"); got != tc.symbol {
				t.Errorf("символ единицы: %q", got)
			}
			if got := nm.AttributeValueName("finish", "matte"); got != "matte finish" {
				t.Errorf("название значения: %q", got)
			}
			if got := nm.AttributeValueName("finish", "gloss"); got != "" {
				t.Errorf("лишняя подпись: %q", got)
			}
		})
	}
}
