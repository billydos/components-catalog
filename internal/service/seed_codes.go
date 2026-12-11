package service

import (
	"sync"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/seed"
)

// seedCodes — объекты сида модуля: коды, чьи названия обеспечены бандлами
// internal/i18n (тест полноты в seed/seed_test.go). Набор постоянен для
// сборки — вычисляется один раз.
var seedCodes = sync.OnceValue(func() map[catalog.NameObject]bool {
	out := make(map[catalog.NameObject]bool)
	for _, object := range seed.Catalog().NameTargets() {
		out[object] = true
	}
	return out
})

// isSeedCode сообщает, входит ли код подраздела в сид модуля: правило
// импорта «новый код несёт name.en» к таким кодам не применяется — их
// английское название уже есть в бандлах.
func isSeedCode(entity catalog.NameEntity, code string) bool {
	return seedCodes()[catalog.NameObject{Entity: entity, Code: code}]
}
