package i18n_test

import (
	"slices"
	"testing"

	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/i18n"
)

// Реестр кодов языков данных (domain) и реестр языков бандлов (i18n) —
// один и тот же набор в одном порядке: i18n не импортирует domain, поэтому
// соответствие закреплено пин-тестом. Новый язык — кодом в обоих реестрах.
func TestLanguageRegistriesMirror(t *testing.T) {
	var codes []i18n.Language
	for _, l := range domain.Languages() {
		codes = append(codes, i18n.Language(l))
	}
	if !slices.Equal(codes, i18n.Languages()) {
		t.Errorf("реестры языков разошлись: domain %v, i18n %v", codes, i18n.Languages())
	}
	if i18n.En != i18n.Language(domain.LanguageEn) {
		t.Errorf("канонический язык domain %q ≠ i18n %q", domain.LanguageEn, i18n.En)
	}
}
