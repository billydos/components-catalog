package service

import (
	"context"
	"slices"
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/storage"
)

// Источники данных записи (план 03 §13, D13): глобальный реестр
// с библиографическим описанием (code — стабильный ключ формата
// наполнения, назначаемый редактором) и направленными ссылками записей
// с заметкой места в источнике. Источники — данные записей (как
// производители): изменения определений инкрементируют data_revision,
// не порождая событий потока по отдельным записям.

// Границы года издания источника: шире year_range атрибутов записи
// (1949–2100) — источники включают досистемные справочники первой
// половины XX века.
const (
	sourceYearMin = 1900
	sourceYearMax = 2100
)

// SourceService — реестр источников данных записей: валидация
// определений корневой секции sources, применение (upsert по коду)
// и чтение.
type SourceService struct {
	app *App
}

// ValidateSourceDefs проверяет определения источников по снимку
// каталога: код (непустой, строчная латиница/цифры/подчёркивание),
// название, тип (словарь source_types), год в границах, списки
// авторов/редакторов/ссылок без пустых элементов и повторов,
// уникальность кодов в наборе. Ошибки — значения (CodeValidationFailed;
// неизвестный словарю тип — CodeUnknownSource).
func (s *SourceService) ValidateSourceDefs(defs []SourceInput, snap *catalog.Snapshot) error {
	return s.Preview(context.Background(), defs, snap)
}

// sourceCodes проверяет ключи до обращения к базе. В частности, код с
// нулевым байтом должен дать одну и ту же ошибку на обеих СУБД.
func sourceCodes(defs []SourceInput) ([]string, error) {
	codes := make([]string, len(defs))
	seen := make(map[string]bool, len(defs))
	for i, d := range defs {
		if d.Code == "" {
			return nil, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcSourceCodeMissing)
		}
		if !sourceCodeValid(d.Code) {
			return nil, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcSourceCodeCharset, d.Code)
		}
		if seen[d.Code] {
			return nil, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcSourceDuplicateCode, d.Code)
		}
		seen[d.Code] = true
		codes[i] = d.Code
	}
	return codes, nil
}

func validateSourceFields(defs []SourceInput, snap *catalog.Snapshot) error {
	for _, d := range defs {
		if d.Title == "" {
			return domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcSourceTitleMissing, d.Code)
		}
		if d.Type == "" {
			return domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcSourceTypeMissing, d.Code)
		}
		if _, ok := snap.SourceType(d.Type); !ok {
			return domain.NewErrorf(domain.CodeUnknownSource,
				domain.MsgSvcSourceTypeUnknown, d.Code, d.Type,
				strings.Join(snap.SourceTypeCodes(), ", "))
		}
		if d.Year != nil && (*d.Year < sourceYearMin || *d.Year > sourceYearMax) {
			return domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcSourceYearRange, d.Code, sourceYearMin, sourceYearMax)
		}
		// Фиксированный порядок проверки списков — детерминированное
		// сообщение при нескольких проблемных списках.
		for _, lc := range []struct {
			field string
			list  []string
		}{
			{"authors", d.Authors}, {"editors", d.Editors}, {"urls", d.URLs},
		} {
			if err := checkSourceList(d.Code, lc.field, lc.list); err != nil {
				return err
			}
		}
	}
	return nil
}

// sourceCodeValid — стабильный ключ реестра: строчная латиница, цифры,
// подчёркивание (переименование кода — несовместимое изменение формата).
func sourceCodeValid(code string) bool {
	if code == "" {
		return false
	}
	for _, r := range code {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
		default:
			return false
		}
	}
	return true
}

// checkSourceList — элементы списка источника: непустые строки без
// повторов (nil — список не задан, допустим; пустой непустой-nil
// список от nil не отличим — «убрать ключ» читателя и есть пустой
// срез).
func checkSourceList(code, field string, list []string) error {
	seen := make(map[string]bool, len(list))
	for _, v := range list {
		if v == "" {
			return domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcSourceListElementBad, code, field)
		}
		if seen[v] {
			return domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcSourceListDuplicate, code, field, v)
		}
		seen[v] = true
	}
	return nil
}

// Apply применяет определения источников (upsert по коду: вставка новой
// строки реестра либо обновление полей и замещение лиц/ссылок целиком).
// Возвращает true, если хотя бы одна строка изменилась: изменение
// инкрементирует data_revision — карточки записей показывают источники,
// ETag /components обязан измениться; повторный импорт того же файла
// ревизию не двигает (идемпотентность). Списки с операциями читаются после блокировки кодов.
func (s *SourceService) Apply(ctx context.Context, defs []SourceInput, snap *catalog.Snapshot) (bool, error) {
	if len(defs) == 0 {
		return false, nil
	}
	codes, err := sourceCodes(defs)
	if err != nil {
		return false, err
	}
	tx, err := s.app.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck — откат нефиксированной транзакции
	if err := tx.LockSources(ctx, codes); err != nil {
		return false, err
	}
	defs, err = resolveSourceEdits(ctx, tx, defs, snap)
	if err != nil {
		return false, err
	}
	changed := false
	for _, d := range defs {
		cur, err := tx.LoadSourceByCode(ctx, d.Code)
		if err != nil {
			return false, err
		}
		row := sourceRowOf(d)
		if cur == nil {
			_, inserted, err := tx.InsertSource(ctx, row)
			if err != nil {
				return false, err
			}
			// Проигранная гонка вставки (параллельный писатель закоммитил
			// тот же код между чтением и вставкой) — не изменение этого
			// применения: ревизию не двигаем.
			if inserted {
				changed = true
			}
			continue
		}
		if !sourceEqual(*cur, row) {
			if err := tx.UpdateSource(ctx, cur.ID, row); err != nil {
				return false, err
			}
			changed = true
		}
	}
	if !changed {
		return false, nil
	}
	if err := tx.BumpDataRevision(ctx); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// ListSources читает весь реестр источников в порядке кода: экспорт
// пишет корневую секцию sources полного реестра — восстановление базы
// из экспортов не теряет источники, на которые не ссылается ни одна
// запись (в том числе при выгрузке одного класса). Постраничное чтение
// UI — Page; полное чтение остаётся форматом экспорта.
func (s *SourceService) ListSources(ctx context.Context) ([]SourceInput, error) {
	rows, err := s.app.db.LoadSources(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SourceInput, len(rows))
	for i := range rows {
		out[i] = sourceInputOf(rows[i])
	}
	return out, nil
}

// Page возвращает страницу реестра источников в порядке кода с общим
// числом строк под фильтром Q (подстрока по коду и названию,
// регистронезависимо: postgres — все алфавиты, sqlite — латиница,
// кириллица в точном регистре); лица и ссылки читаются только по
// строкам страницы. Валидация — CodeValidationFailed:
// 1 ≤ limit ≤ SourcesLimitMax, offset ≥ 0 (встраиваемым потребителям
// Go API — тот же контракт, что у REST).
func (s *SourceService) Page(ctx context.Context, q SourcesQuery) (SourcesPage, error) {
	tx, err := s.app.db.BeginReadOnly(ctx)
	if err != nil {
		return SourcesPage{}, err
	}
	defer tx.Rollback() //nolint:errcheck — транзакция чтения
	return sourcePage(ctx, tx, q)
}

// SourcePage читает страницу реестра в том же снимке, что и названия типов.
func (rv *ReadView) SourcePage(ctx context.Context, q SourcesQuery) (SourcesPage, error) {
	return sourcePage(ctx, rv.tx, q)
}

func sourcePage(ctx context.Context, tx *storage.Tx, q SourcesQuery) (SourcesPage, error) {
	if q.Limit < 1 || q.Limit > SourcesLimitMax {
		return SourcesPage{}, domain.NewErrorf(domain.CodeValidationFailed,
			domain.MsgApiLimitRange, SourcesLimitMax)
	}
	if q.Offset < 0 {
		return SourcesPage{}, domain.NewErrorf(domain.CodeValidationFailed,
			domain.MsgApiOffsetNonNeg)
	}
	rows, total, err := tx.LoadSourcePage(ctx,
		strings.TrimSpace(q.Q), q.Limit, q.Offset)
	if err != nil {
		return SourcesPage{}, err
	}
	out := SourcesPage{Items: make([]SourceInput, len(rows)),
		Total: total, Limit: q.Limit, Offset: q.Offset}
	for i := range rows {
		out.Items[i] = sourceInputOf(rows[i])
	}
	return out, nil
}

// ByCodes читает определения по списку кодов — метки уже выбранных
// значений селекторов (CC-17): до SourcesCodesMax кодов, повтор кода —
// первое вхождение, порядок результата — порядок кодов входа,
// неизвестный код — дырка (пропуск, не ошибка: удалённый код не должен
// ронять метки). Валидация потолка — CodeValidationFailed.
func (s *SourceService) ByCodes(ctx context.Context, codes []string) ([]SourceInput, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	if len(codes) > SourcesCodesMax {
		return nil, domain.NewErrorf(domain.CodeValidationFailed,
			domain.MsgSvcSourceCodesMax, SourcesCodesMax)
	}
	rows, err := s.app.db.LoadSourcesByCodes(ctx, codes)
	if err != nil {
		return nil, err
	}
	out := make([]SourceInput, len(rows))
	for i := range rows {
		out[i] = sourceInputOf(rows[i])
	}
	return out, nil
}

// GetByCode читает определение источника по коду; nil — код не найден.
func (s *SourceService) GetByCode(ctx context.Context, code string) (*SourceInput, error) {
	tx, err := s.app.db.BeginReadOnly(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck — чтение без побочных эффектов
	row, err := tx.LoadSourceByCode(ctx, code)
	if err != nil || row == nil {
		return nil, err
	}
	def := sourceInputOf(*row)
	return &def, nil
}

// Delete удаляет источник без ссылок записей: связанный — ошибка
// source_in_use (семантика отказа, не каскада: ссылки записей — данные
// этих записей), false без ошибки — кода в реестре нет. Удаление
// атомарно (NOT EXISTS в самом DELETE — ссылка, добавленная параллельным
// писателем, блокирует удаление) и инкрементирует data_revision без
// событий потока — изменения реестра, как у Apply.
func (s *SourceService) Delete(ctx context.Context, code string) (bool, error) {
	tx, err := s.app.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck — откат нефиксированной транзакции
	if err := tx.LockSources(ctx, []string{code}); err != nil {
		return false, err
	}
	deleted, inUse, err := tx.DeleteSourceByCode(ctx, code)
	if err != nil {
		return false, err
	}
	if !deleted {
		if inUse {
			return false, domain.NewErrorf(domain.CodeSourceInUse,
				domain.MsgSvcSourceInUse, code)
		}
		return false, nil
	}
	if err := tx.BumpDataRevision(ctx); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// sourceInputOf — входное определение из строки хранилища.
func sourceInputOf(r storage.SourceRow) SourceInput {
	return SourceInput{
		Code: r.Code, Title: r.Title, Type: r.Type,
		Year: r.Year, Publisher: r.Publisher, Edition: r.Edition, ISBN: r.ISBN,
		Authors: r.Authors, Editors: r.Editors, URLs: r.URLs,
	}
}

// sourceRowOf — строка хранилища из входного определения.
func sourceRowOf(d SourceInput) storage.SourceRow {
	return storage.SourceRow{
		Code: d.Code, Title: d.Title, Type: d.Type, Year: d.Year,
		Publisher: d.Publisher, Edition: d.Edition, ISBN: d.ISBN,
		Authors: d.Authors, Editors: d.Editors, URLs: d.URLs,
	}
}

// sourceEqual — сравнение определения с текущей строкой (идемпотентность
// применения: полное совпадение полей и списков — не изменение).
func sourceEqual(cur, row storage.SourceRow) bool {
	eqYear := func() bool {
		switch {
		case cur.Year == nil && row.Year == nil:
			return true
		case cur.Year == nil || row.Year == nil:
			return false
		default:
			return *cur.Year == *row.Year
		}
	}
	return cur.Code == row.Code && cur.Title == row.Title && cur.Type == row.Type &&
		eqYear() && cur.Publisher == row.Publisher && cur.Edition == row.Edition &&
		cur.ISBN == row.ISBN && slices.Equal(cur.Authors, row.Authors) &&
		slices.Equal(cur.Editors, row.Editors) && slices.Equal(cur.URLs, row.URLs)
}

// lockDeviceSources собирает обе стороны замены до разрешения ссылок.
// Писатели берут блокировки в одном порядке при смене источника записи
// и при очистке источников, утративших последнюю ссылку.
func lockDeviceSources(ctx context.Context, tx *storage.Tx, old []stateSource, refs []SourceRefInput) error {
	codes := make([]string, 0, len(old)+len(refs))
	for _, src := range old {
		codes = append(codes, src.Code)
	}
	for _, ref := range refs {
		codes = append(codes, ref.Code)
	}
	return tx.LockSources(ctx, codes)
}

// resolveDeviceSources разрешает ссылки записи на источники по реестру
// (в транзакции чтения либо записи — единый снимок с прочими чтениями
// конвейера): пустые кода и повторы — ошибки, неизвестный код —
// unknown_source; возвращаются id строк реестра с заметками в
// каноническом порядке по коду. В контрольном прогоне учитываются
// определения корневой секции sources и удаление сирот предыдущими
// записями файла. Удаление действует и на определения из того же файла.
func resolveDeviceSources(ctx context.Context, tx *storage.Tx, in []SourceRefInput,
	pending PendingDesignations) ([]storage.DeviceSourceRef, error) {
	if len(in) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(in))
	refs := make([]resolvedRef, 0, len(in))
	for _, ref := range in {
		if ref.Code == "" {
			return nil, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcDeviceSourceEmpty)
		}
		if seen[ref.Code] {
			return nil, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcDeviceSourceDuplicate, ref.Code)
		}
		seen[ref.Code] = true
		refs = append(refs, resolvedRef{code: ref.Code, note: ref.Note})
	}
	slices.SortStableFunc(refs, func(x, y resolvedRef) int { return strings.Compare(x.code, y.code) })
	out := make([]storage.DeviceSourceRef, 0, len(refs))
	for _, r := range refs {
		if pending.preview != nil && pending.preview.pruned[r.code] {
			return nil, domain.NewErrorf(domain.CodeUnknownSource,
				domain.MsgSvcDeviceSourceNotFound, r.code)
		}
		id, found, err := tx.FindSourceID(ctx, r.code)
		if err != nil {
			return nil, err
		}
		if !found {
			if pending.Sources != nil && pending.Sources(r.code) {
				continue
			}
			return nil, domain.NewErrorf(domain.CodeUnknownSource,
				domain.MsgSvcDeviceSourceNotFound, r.code)
		}
		out = append(out, storage.DeviceSourceRef{SourceID: id, Note: r.note})
	}
	return out, nil
}

// stateSourcesOf — ссылки состояния из разрешённых строк (код теряется
// при подстановке id — состояние сравнивает по коду, поэтому коды
// берутся из входа в том же каноническом порядке).
func stateSourcesOf(in []SourceRefInput) []stateSource {
	refs := make([]resolvedRef, 0, len(in))
	for _, ref := range in {
		refs = append(refs, resolvedRef{code: ref.Code, note: ref.Note})
	}
	slices.SortStableFunc(refs, func(x, y resolvedRef) int { return strings.Compare(x.code, y.code) })
	out := make([]stateSource, 0, len(refs))
	for _, r := range refs {
		out = append(out, stateSource{Code: r.code, Note: r.note})
	}
	return out
}

// resolvedRef — временная форма ссылки до подстановки id.
type resolvedRef struct {
	code string
	note string
}
