package service

import (
	"sync"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/seed"
)

// seedSnapshot — снимок стартового каталога в памяти: строится один раз,
// как при сидировании пустой базы. Для работы без базы — отображаемые
// названия (данные, D15) там, где база не открыта (разбор обозначений
// CLI без --db). Ошибкой завершается только расхождение сида с
// метасхемой — его не допускают тесты сида.
var seedSnapshot = sync.OnceValues(func() (*catalog.Snapshot, error) {
	snap, problems := catalog.ApplyCatalog(nil, seed.Catalog())
	if len(problems) > 0 {
		return nil, domain.NewErrorf(domain.CodeInternal, domain.MsgInternalError,
			problems[0].Message)
	}
	return snap, nil
})

// SeedSnapshot возвращает снимок стартового каталога в памяти (тот же
// состав, что получает пустая база при открытии): названия разрешаются
// методами снимка (NameIn, NameOrCode). Каждый вызов даёт собственную
// копию — изменение полей возврата не затрагивает других потребителей.
func SeedSnapshot() (*catalog.Snapshot, error) {
	snap, err := seedSnapshot()
	if err != nil {
		return nil, err
	}
	return snap.Clone(), nil
}
