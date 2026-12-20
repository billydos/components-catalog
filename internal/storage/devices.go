package storage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/billydos/components-catalog/internal/domain"
)

// Строчные типы транспорта устройств: только данные, без семантики секций
// (она — сервисный слой).

// DeviceRow — строка devices.
type DeviceRow struct {
	Version     int64
	ID          int64
	Kind        domain.Kind
	System      domain.System
	Designation string
}

// ParamValue — значение параметра с условиями (строка parameter_values
// вместе с parameter_value_conditions).
type ParamValue struct {
	Parameter  string
	Exact      *float64
	Min        *float64
	Max        *float64
	Text       *string
	Conditions []Cond
}

// Cond — условие измерения со значением.
type Cond struct {
	Code  string
	Value float64
}

// ValueRow — значение в контексте устройства: данные типа (VariantID = nil)
// либо исполнения (VariantID = id варианта).
type ValueRow struct {
	VariantID *int64
	Value     ParamValue
}

// VariantRow — строка device_variants.
type VariantRow struct {
	ID        int64
	Label     string
	SortOrder int
}

// AttrRow — значение атрибута записи: скалярные типы — ровно одно из
// Text/Num/Bool (первая строка группы кода), тексты всех строк группы —
// в Texts в порядке sort_order (тип text_list: список заметок; скаляр —
// ноль либо один элемент). Localized — варианты локализуемого атрибута по
// языкам (D14: строки с непустым lang), в порядке языков чтения; Text/Texts
// при этом не заданы, кроме смешанной группы (строки без языка идут
// первыми). Какой поле читать — решает потребитель по типу атрибута
// каталога; хранилище группировку строк не семантизирует.
type AttrRow struct {
	Attribute string
	Text      *string
	Texts     []string
	Localized []LocalizedRow
	Num       *float64
	Bool      *bool
}

// LocalizedRow — вариант текста значения атрибута на одном языке
// (непустой lang): Text — первый элемент, Texts — элементы по порядку
// sort_order (ltext — один, ltext_list — список).
type LocalizedRow struct {
	Lang  string
	Text  *string
	Texts []string
}

// AnalogRow — исходящая ссылка-аналог: цель с обозначением и системой
// (направленность — D8: строка принадлежит владельцу device_id).
type AnalogRow struct {
	TargetID    int64
	Designation string
	System      domain.System
	Note        string
}

// BacklinkRow — встречная ссылка: запись, указавшая устройство аналогом.
type BacklinkRow struct {
	SourceID    int64
	Kind        domain.Kind
	Designation string
	System      domain.System
	Note        string
}

// SynonymRow — историческое название записи (синоним, план 03 §9): строка
// принадлежит владельцу device_id; YearFrom/YearTo — годы употребления
// имени (nil — не задано).
type SynonymRow struct {
	Designation string
	Note        string
	YearFrom    *int
	YearTo      *int
	SortOrder   int
}

// SynonymOwnerRow — владелец синонима: запись, чьим историческим
// названием является обозначение (разрешение синонима и конфликты
// уникальности).
type SynonymOwnerRow struct {
	DeviceID    int64
	Kind        domain.Kind
	Designation string
}

// Чтение (пул чтения вне транзакций либо соединение транзакции записи).

func (d *DB) FindDevice(ctx context.Context, kind domain.Kind, designation string) (*DeviceRow, error) {
	return findDevice(ctx, d.reads, kind, designation)
}

// FindDeviceAnyKind ищет запись по обозначению без фильтра классом
// (разрешение аналогов, find).
func (d *DB) FindDeviceAnyKind(ctx context.Context, designation string) (*DeviceRow, error) {
	return findDeviceAnyKind(ctx, d.reads, designation)
}

// FindDeviceAnyKind ищет в снимке транзакции первую запись по обозначению.
func (tx *Tx) FindDeviceAnyKind(ctx context.Context, designation string) (*DeviceRow, error) {
	return findDeviceAnyKind(ctx, tx.tx, designation)
}

// FindSynonymOwner возвращает запись-владельца синонима по каноническому
// обозначению синонима (kind == "" — любой класс, детерминированно первая
// по kind_code, как FindDeviceAnyKind); nil — синонима нет. Уникальность
// (синоним не равен обозначению записи и не принадлежит двум записям) —
// инвариант сервисного слоя, читающий метод выбирает первую строку.
func (d *DB) FindSynonymOwner(ctx context.Context, kind domain.Kind, designation string) (*SynonymOwnerRow, error) {
	return findSynonymOwner(ctx, d.reads, kind, designation)
}

func (t *Tx) FindSynonymOwner(ctx context.Context, kind domain.Kind, designation string) (*SynonymOwnerRow, error) {
	return findSynonymOwner(ctx, t.tx, kind, designation)
}

func findSynonymOwner(ctx context.Context, q queryer, kind domain.Kind, designation string) (*SynonymOwnerRow, error) {
	where := `s.designation = @designation`
	args := map[string]any{"designation": designation}
	if kind != "" {
		where += ` AND d.kind_code = @kind`
		args["kind"] = string(kind)
	}
	row := queryRowContext(ctx, q, `
SELECT s.device_id, d.kind_code, d.designation
FROM device_synonyms s
JOIN devices d ON d.id = s.device_id
WHERE `+where+`
ORDER BY d.kind_code, d.designation
LIMIT 1`, args)
	var r SynonymOwnerRow
	err := row.Scan(&r.DeviceID, &r.Kind, &r.Designation)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ListDeviceIDsByKind перечисляет id записей класса в порядке
// (designation) — единый снимок одного запроса: последовательный обход
// страниц по OFFSET на живой базе даёт дубли и пропуски (экспорт).
func (d *DB) ListDeviceIDsByKind(ctx context.Context, kind domain.Kind) ([]int64, error) {
	rows, err := queryContext(ctx, d.reads, `
SELECT id FROM devices
WHERE kind_code = @kind
ORDER BY designation`,
		map[string]any{"kind": string(kind)})
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck — чтение завершилось
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (t *Tx) FindDevice(ctx context.Context, kind domain.Kind, designation string) (*DeviceRow, error) {
	return findDevice(ctx, t.tx, kind, designation)
}

func findDevice(ctx context.Context, q queryer, kind domain.Kind, designation string) (*DeviceRow, error) {
	row := queryRowContext(ctx, q, `
SELECT id, kind_code, system_code, designation, version FROM devices
WHERE kind_code = @kind AND designation = @designation`,
		map[string]any{"kind": string(kind), "designation": designation})
	return scanDevice(row)
}

func findDeviceAnyKind(ctx context.Context, q queryer, designation string) (*DeviceRow, error) {
	row := queryRowContext(ctx, q, `
SELECT id, kind_code, system_code, designation, version FROM devices
WHERE designation = @designation
ORDER BY kind_code
LIMIT 1`,
		map[string]any{"designation": designation})
	return scanDevice(row)
}

func scanDevice(row *sql.Row) (*DeviceRow, error) {
	var r DeviceRow
	err := row.Scan(&r.ID, &r.Kind, &r.System, &r.Designation, &r.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// LoadFields — поля разбора обозначения (порядок алфавитный — стабильно
// для карточки и сравнения состояний).
func (d *DB) LoadFields(ctx context.Context, deviceID int64) ([]domain.Field, error) {
	return loadFields(ctx, d.reads, deviceID)
}

func (t *Tx) LoadFields(ctx context.Context, deviceID int64) ([]domain.Field, error) {
	return loadFields(ctx, t.tx, deviceID)
}

func loadFields(ctx context.Context, q queryer, deviceID int64) ([]domain.Field, error) {
	rows, err := queryContext(ctx, q, `
SELECT field, text_value, num_value FROM device_designation_fields
WHERE device_id = @id ORDER BY field`,
		map[string]any{"id": deviceID})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Field
	for rows.Next() {
		var name string
		var text sql.NullString
		var num sql.NullFloat64
		if err := rows.Scan(&name, &text, &num); err != nil {
			return nil, err
		}
		switch {
		case text.Valid:
			out = append(out, domain.TextField(name, text.String))
		case num.Valid:
			out = append(out, domain.NumField(name, num.Float64))
		default:
			out = append(out, domain.TextField(name, ""))
		}
	}
	return out, rows.Err()
}

func (t *Tx) LoadAttributes(ctx context.Context, deviceID int64) ([]AttrRow, error) {
	return loadAttributes(ctx, t.tx, deviceID)
}

// LoadVariantAttributesByIDs — атрибуты исполнений по списку id
// исполнений (карточки, слитое состояние Upsert). Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (t *Tx) LoadVariantAttributesByIDs(ctx context.Context, ids []int64) (map[int64][]AttrRow, error) {
	return loadVariantAttributesByIDs(ctx, t.tx, ids, nil)
}

// LoadVariantAttributesByIDsCodes — атрибуты исполнений по списку id
// исполнений и кодов атрибутов (пакетная проекция колонок значений
// поиска); вызывается в транзакции чтения — согласованный снимок.
// Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (t *Tx) LoadVariantAttributesByIDsCodes(ctx context.Context, ids []int64, codes []string) (map[int64][]AttrRow, error) {
	return loadVariantAttributesByIDs(ctx, t.tx, ids, codes)
}

func loadVariantAttributesByIDs(ctx context.Context, q queryer, ids []int64, codes []string) (map[int64][]AttrRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make(map[int64][]AttrRow, len(ids))
	err := eachIDChunk(ids, func(chunk []int64) error {
		args := make(map[string]any, len(chunk))
		where := `WHERE variant_id IN ` + inList("id", chunk, args)
		if len(codes) > 0 {
			where += ` AND attribute_code IN ` + inTextList("code", codes, args)
		}
		rows, err := queryContext(ctx, q, `
SELECT variant_id, attribute_code, lang, text_value, num_value, bool_value
FROM device_variant_attribute_values
`+where+` ORDER BY variant_id, attribute_code, lang, sort_order`, args)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var code, lang string
			var text sql.NullString
			var num sql.NullFloat64
			var b sql.NullInt64
			if err := rows.Scan(&id, &code, &lang, &text, &num, &b); err != nil {
				return err
			}
			out[id] = appendAttrRow(out[id], code, lang, text, num, b)
		}
		return rows.Err()
	})
	return out, err
}

func loadAttributes(ctx context.Context, q queryer, deviceID int64) ([]AttrRow, error) {
	rows, err := queryContext(ctx, q, `
SELECT attribute_code, lang, text_value, num_value, bool_value FROM device_attribute_values
WHERE device_id = @id ORDER BY attribute_code, lang, sort_order`,
		map[string]any{"id": deviceID})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AttrRow
	for rows.Next() {
		var code, lang string
		var text sql.NullString
		var num sql.NullFloat64
		var b sql.NullInt64
		if err := rows.Scan(&code, &lang, &text, &num, &b); err != nil {
			return nil, err
		}
		out = appendAttrRow(out, code, lang, text, num, b)
	}
	return out, rows.Err()
}

// appendAttrRow добавляет строку таблицы значений атрибутов в накопитель
// сгруппированных по коду значений: строки одного кода сливаются в один
// AttrRow, скалярные поля — из первой строки группы. Строки без языка
// сливаются в Text/Texts по порядку sort_order; строки с языком — в
// Localized по языку (вариант на язык). Строки обязаны приходить
// упорядоченными по коду, языку и sort_order внутри.
func appendAttrRow(out []AttrRow, code, lang string, text sql.NullString, num sql.NullFloat64, b sql.NullInt64) []AttrRow {
	n := len(out)
	if n == 0 || out[n-1].Attribute != code {
		// Первая строка группы кода: без языка — открывает Text/Texts и
		// несёт скаляры; с языком — только группу (Text/Texts не заданы).
		out = append(out, AttrRow{Attribute: code})
		n++
		if lang == "" {
			r := &out[n-1]
			if text.Valid {
				s := text.String
				r.Text = &s
			}
			if num.Valid {
				f := num.Float64
				r.Num = &f
			}
			if b.Valid {
				v := b.Int64 != 0
				r.Bool = &v
			}
		}
	}
	if !text.Valid {
		return out
	}
	r := &out[n-1]
	if lang == "" {
		r.Texts = append(r.Texts, text.String)
		return out
	}
	k := len(r.Localized) - 1
	if k < 0 || r.Localized[k].Lang != lang {
		r.Localized = append(r.Localized, LocalizedRow{Lang: lang})
		k++
	}
	v := &r.Localized[k]
	s := text.String
	if v.Text == nil {
		v.Text = &s
	}
	v.Texts = append(v.Texts, s)
	return out
}

// loadValues — все значения параметров устройства (тип в целом и исполнения)
// с условиями; порядок детерминирован: сначала данные типа, затем значения
// вариантов по (variant_id, sort_order, id); условия — по коду.
func (t *Tx) LoadValues(ctx context.Context, deviceID int64) ([]ValueRow, error) {
	return loadValues(ctx, t.tx, deviceID)
}

func loadValues(ctx context.Context, q queryer, deviceID int64) ([]ValueRow, error) {
	rows, err := queryContext(ctx, q, `
SELECT pv.id, pv.variant_id, pv.parameter_code, pv.value_exact, pv.value_min,
       pv.value_max, pv.value_text, pvc.condition_code, pvc.value
FROM parameter_values pv
LEFT JOIN parameter_value_conditions pvc ON pvc.parameter_value_id = pv.id
WHERE pv.device_id = @id
ORDER BY (CASE WHEN pv.variant_id IS NULL THEN 0 ELSE 1 END),
         pv.variant_id, pv.sort_order, pv.id, pvc.condition_code`,
		map[string]any{"id": deviceID})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ValueRow
	byID := make(map[int64]int)
	for rows.Next() {
		var id int64
		var variant sql.NullInt64
		var parameter string
		var exact, minv, maxv sql.NullFloat64
		var text sql.NullString
		var condCode sql.NullString
		var condValue sql.NullFloat64
		if err := rows.Scan(&id, &variant, &parameter, &exact, &minv, &maxv, &text,
			&condCode, &condValue); err != nil {
			return nil, err
		}
		idx, ok := byID[id]
		if !ok {
			vr := ValueRow{Value: ParamValue{Parameter: parameter}}
			if variant.Valid {
				vid := variant.Int64
				vr.VariantID = &vid
			}
			if exact.Valid {
				f := exact.Float64
				vr.Value.Exact = &f
			}
			if minv.Valid {
				f := minv.Float64
				vr.Value.Min = &f
			}
			if maxv.Valid {
				f := maxv.Float64
				vr.Value.Max = &f
			}
			if text.Valid {
				s := text.String
				vr.Value.Text = &s
			}
			out = append(out, vr)
			byID[id] = len(out) - 1
			idx = byID[id]
		}
		if condCode.Valid && condValue.Valid {
			out[idx].Value.Conditions = append(out[idx].Value.Conditions,
				Cond{Code: condCode.String, Value: condValue.Float64})
		}
	}
	return out, rows.Err()
}

func (t *Tx) LoadVariants(ctx context.Context, deviceID int64) ([]VariantRow, error) {
	return loadVariants(ctx, t.tx, deviceID)
}

func loadVariants(ctx context.Context, q queryer, deviceID int64) ([]VariantRow, error) {
	rows, err := queryContext(ctx, q, `
SELECT id, label, sort_order FROM device_variants
WHERE device_id = @id ORDER BY sort_order, id`,
		map[string]any{"id": deviceID})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VariantRow
	for rows.Next() {
		var r VariantRow
		var label sql.NullString
		if err := rows.Scan(&r.ID, &label, &r.SortOrder); err != nil {
			return nil, err
		}
		r.Label = nullableStr(label)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (d *DB) LoadManufacturers(ctx context.Context, deviceID int64) ([]string, error) {
	return loadManufacturers(ctx, d.reads, deviceID)
}

func (t *Tx) LoadManufacturers(ctx context.Context, deviceID int64) ([]string, error) {
	return loadManufacturers(ctx, t.tx, deviceID)
}

func loadManufacturers(ctx context.Context, q queryer, deviceID int64) ([]string, error) {
	rows, err := queryContext(ctx, q, `
SELECT m.name FROM manufacturers m
JOIN device_manufacturers dm ON dm.manufacturer_id = m.id
WHERE dm.device_id = @id ORDER BY m.name`,
		map[string]any{"id": deviceID})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

func (t *Tx) LoadOutgoingAnalogs(ctx context.Context, deviceID int64) ([]AnalogRow, error) {
	return loadOutgoingAnalogs(ctx, t.tx, deviceID)
}

// LoadSynonyms — исторические названия записи (порядок — sort_order,
// затем обозначение: детерминирован между диалектами).
func (t *Tx) LoadSynonyms(ctx context.Context, deviceID int64) ([]SynonymRow, error) {
	rows, err := queryContext(ctx, t.tx, `
SELECT designation, note, year_from, year_to, sort_order
FROM device_synonyms
WHERE device_id = @id
ORDER BY sort_order, designation`,
		map[string]any{"id": deviceID})
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck — чтение завершилось
	var out []SynonymRow
	for rows.Next() {
		var r SynonymRow
		var note sql.NullString
		var yearFrom, yearTo sql.NullInt64
		if err := rows.Scan(&r.Designation, &note, &yearFrom, &yearTo, &r.SortOrder); err != nil {
			return nil, err
		}
		r.Note = nullableStr(note)
		r.YearFrom = nullableYear(yearFrom)
		r.YearTo = nullableYear(yearTo)
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadOutgoingAnalogs(ctx context.Context, q queryer, deviceID int64) ([]AnalogRow, error) {
	rows, err := queryContext(ctx, q, `
SELECT a.analog_device_id, t.designation, t.system_code, a.note
FROM device_analogs a
JOIN devices t ON t.id = a.analog_device_id
WHERE a.device_id = @id
ORDER BY t.designation`,
		map[string]any{"id": deviceID})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AnalogRow
	for rows.Next() {
		var r AnalogRow
		var note sql.NullString
		if err := rows.Scan(&r.TargetID, &r.Designation, &r.System, &note); err != nil {
			return nil, err
		}
		r.Note = nullableStr(note)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Пакетное чтение карточек: по одному SELECT с device_id IN (…) на таблицу
// на чанк списка (предел maxInList аргументов оператора), группировка по
// записям — в Go (образец — loadSearchFields); порядок строк внутри записи
// — как у одиночных загрузчиков.

// nullableYear — год из NULL-допустимой колонки: NULL — не задано.
func nullableYear(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	y := int(v.Int64)
	return &y
}

// FindDevicesByIDs — записи по списку стабильных id; повторяющиеся id
// входа игнорируются (учитывается первое вхождение). Параллельно удалённые
// в результате отсутствуют; порядок строк — по id.
func (d *DB) FindDevicesByIDs(ctx context.Context, ids []int64) ([]*DeviceRow, error) {
	return findDevicesByIDs(ctx, d.reads, ids)
}

func (t *Tx) FindDevicesByIDs(ctx context.Context, ids []int64) ([]*DeviceRow, error) {
	return findDevicesByIDs(ctx, t.tx, ids)
}

func findDevicesByIDs(ctx context.Context, q queryer, ids []int64) ([]*DeviceRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var out []*DeviceRow
	err := eachIDChunk(ids, func(chunk []int64) error {
		args := make(map[string]any, len(chunk))
		rows, err := queryContext(ctx, q, `
SELECT id, kind_code, system_code, designation, version FROM devices
WHERE id IN `+inList("id", chunk, args)+` ORDER BY id`, args)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r DeviceRow
			if err := rows.Scan(&r.ID, &r.Kind, &r.System, &r.Designation, &r.Version); err != nil {
				return err
			}
			out = append(out, &r)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b *DeviceRow) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

// LoadFieldsByIDs — поля разбора обозначений по списку записей. Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (d *DB) LoadFieldsByIDs(ctx context.Context, ids []int64) (map[int64][]domain.Field, error) {
	return loadFieldsByIDs(ctx, d.reads, ids)
}

func (t *Tx) LoadFieldsByIDs(ctx context.Context, ids []int64) (map[int64][]domain.Field, error) {
	return loadFieldsByIDs(ctx, t.tx, ids)
}

func loadFieldsByIDs(ctx context.Context, q queryer, ids []int64) (map[int64][]domain.Field, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make(map[int64][]domain.Field, len(ids))
	err := eachIDChunk(ids, func(chunk []int64) error {
		args := make(map[string]any, len(chunk))
		rows, err := queryContext(ctx, q, `
SELECT device_id, field, text_value, num_value FROM device_designation_fields
WHERE device_id IN `+inList("id", chunk, args)+` ORDER BY device_id, field`, args)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var name string
			var text sql.NullString
			var num sql.NullFloat64
			if err := rows.Scan(&id, &name, &text, &num); err != nil {
				return err
			}
			switch {
			case text.Valid:
				out[id] = append(out[id], domain.TextField(name, text.String))
			case num.Valid:
				out[id] = append(out[id], domain.NumField(name, num.Float64))
			default:
				out[id] = append(out[id], domain.TextField(name, ""))
			}
		}
		return rows.Err()
	})
	return out, err
}

// LoadAttributesByIDs — значения атрибутов по списку записей. Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (d *DB) LoadAttributesByIDs(ctx context.Context, ids []int64) (map[int64][]AttrRow, error) {
	return loadAttributesByIDs(ctx, d.reads, ids, nil)
}

// LoadAttributesByIDsCodes — значения атрибутов по списку записей
// и кодов атрибутов (пакетная проекция колонок значений поиска).
// Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (d *DB) LoadAttributesByIDsCodes(ctx context.Context, ids []int64, codes []string) (map[int64][]AttrRow, error) {
	return loadAttributesByIDs(ctx, d.reads, ids, codes)
}

func (t *Tx) LoadAttributesByIDs(ctx context.Context, ids []int64) (map[int64][]AttrRow, error) {
	return loadAttributesByIDs(ctx, t.tx, ids, nil)
}

// LoadAttributesByIDsCodes — значения атрибутов по списку записей
// и кодов атрибутов; вызывается в транзакции чтения — согласованный
// снимок с прочими чтениями страницы. Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (t *Tx) LoadAttributesByIDsCodes(ctx context.Context, ids []int64, codes []string) (map[int64][]AttrRow, error) {
	return loadAttributesByIDs(ctx, t.tx, ids, codes)
}

func loadAttributesByIDs(ctx context.Context, q queryer, ids []int64, codes []string) (map[int64][]AttrRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make(map[int64][]AttrRow, len(ids))
	err := eachIDChunk(ids, func(chunk []int64) error {
		args := make(map[string]any, len(chunk))
		where := `WHERE device_id IN ` + inList("id", chunk, args)
		if len(codes) > 0 {
			where += ` AND attribute_code IN ` + inTextList("code", codes, args)
		}
		rows, err := queryContext(ctx, q, `
SELECT device_id, attribute_code, lang, text_value, num_value, bool_value
FROM device_attribute_values
`+where+` ORDER BY device_id, attribute_code, lang, sort_order`, args)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var code, lang string
			var text sql.NullString
			var num sql.NullFloat64
			var b sql.NullInt64
			if err := rows.Scan(&id, &code, &lang, &text, &num, &b); err != nil {
				return err
			}
			out[id] = appendAttrRow(out[id], code, lang, text, num, b)
		}
		return rows.Err()
	})
	return out, err
}

// LoadValuesByIDs — все значения параметров (тип в целом и исполнения)
// с условиями по списку записей; порядок строк внутри записи — как у
// LoadValues. Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (d *DB) LoadValuesByIDs(ctx context.Context, ids []int64) (map[int64][]ValueRow, error) {
	return loadValuesByIDs(ctx, d.reads, ids, nil)
}

// LoadValuesByIDsCodes — значения параметров (тип в целом и исполнения)
// с условиями по списку записей и кодов параметров (пакетная проекция
// колонок значений поиска). Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (d *DB) LoadValuesByIDsCodes(ctx context.Context, ids []int64, codes []string) (map[int64][]ValueRow, error) {
	return loadValuesByIDs(ctx, d.reads, ids, codes)
}

func (t *Tx) LoadValuesByIDs(ctx context.Context, ids []int64) (map[int64][]ValueRow, error) {
	return loadValuesByIDs(ctx, t.tx, ids, nil)
}

// LoadValuesByIDsCodes — значения параметров с условиями по списку
// записей и кодов параметров; вызывается в транзакции чтения —
// согласованный снимок с прочими чтениями страницы. Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (t *Tx) LoadValuesByIDsCodes(ctx context.Context, ids []int64, codes []string) (map[int64][]ValueRow, error) {
	return loadValuesByIDs(ctx, t.tx, ids, codes)
}

func loadValuesByIDs(ctx context.Context, q queryer, ids []int64, codes []string) (map[int64][]ValueRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make(map[int64][]ValueRow, len(ids))
	pos := make(map[int64]int) // parameter_values.id → индекс в out[device_id]
	err := eachIDChunk(ids, func(chunk []int64) error {
		args := make(map[string]any, len(chunk))
		where := `WHERE pv.device_id IN ` + inList("id", chunk, args)
		if len(codes) > 0 {
			where += ` AND pv.parameter_code IN ` + inTextList("code", codes, args)
		}
		rows, err := queryContext(ctx, q, `
SELECT pv.device_id, pv.id, pv.variant_id, pv.parameter_code, pv.value_exact, pv.value_min,
       pv.value_max, pv.value_text, pvc.condition_code, pvc.value
FROM parameter_values pv
LEFT JOIN parameter_value_conditions pvc ON pvc.parameter_value_id = pv.id
`+where+`
ORDER BY pv.device_id, (CASE WHEN pv.variant_id IS NULL THEN 0 ELSE 1 END),
         pv.variant_id, pv.sort_order, pv.id, pvc.condition_code`, args)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var devID, id int64
			var variant sql.NullInt64
			var parameter string
			var exact, minv, maxv sql.NullFloat64
			var text sql.NullString
			var condCode sql.NullString
			var condValue sql.NullFloat64
			if err := rows.Scan(&devID, &id, &variant, &parameter, &exact, &minv, &maxv, &text,
				&condCode, &condValue); err != nil {
				return err
			}
			idx, ok := pos[id]
			if !ok {
				vr := ValueRow{Value: ParamValue{Parameter: parameter}}
				if variant.Valid {
					vid := variant.Int64
					vr.VariantID = &vid
				}
				if exact.Valid {
					f := exact.Float64
					vr.Value.Exact = &f
				}
				if minv.Valid {
					f := minv.Float64
					vr.Value.Min = &f
				}
				if maxv.Valid {
					f := maxv.Float64
					vr.Value.Max = &f
				}
				if text.Valid {
					s := text.String
					vr.Value.Text = &s
				}
				out[devID] = append(out[devID], vr)
				pos[id] = len(out[devID]) - 1
				idx = pos[id]
			}
			if condCode.Valid && condValue.Valid {
				slice := out[devID]
				slice[idx].Value.Conditions = append(slice[idx].Value.Conditions,
					Cond{Code: condCode.String, Value: condValue.Float64})
			}
		}
		return rows.Err()
	})
	return out, err
}

// LoadVariantsByIDs — исполнения по списку записей. Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (d *DB) LoadVariantsByIDs(ctx context.Context, ids []int64) (map[int64][]VariantRow, error) {
	return loadVariantsByIDs(ctx, d.reads, ids)
}

func (t *Tx) LoadVariantsByIDs(ctx context.Context, ids []int64) (map[int64][]VariantRow, error) {
	return loadVariantsByIDs(ctx, t.tx, ids)
}

func loadVariantsByIDs(ctx context.Context, q queryer, ids []int64) (map[int64][]VariantRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make(map[int64][]VariantRow, len(ids))
	err := eachIDChunk(ids, func(chunk []int64) error {
		args := make(map[string]any, len(chunk))
		rows, err := queryContext(ctx, q, `
SELECT device_id, id, label, sort_order FROM device_variants
WHERE device_id IN `+inList("id", chunk, args)+` ORDER BY device_id, sort_order, id`, args)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var r VariantRow
			var label sql.NullString
			if err := rows.Scan(&id, &r.ID, &label, &r.SortOrder); err != nil {
				return err
			}
			r.Label = nullableStr(label)
			out[id] = append(out[id], r)
		}
		return rows.Err()
	})
	return out, err
}

// LoadManufacturersByIDs — производители по списку записей. Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (d *DB) LoadManufacturersByIDs(ctx context.Context, ids []int64) (map[int64][]string, error) {
	return loadManufacturersByIDs(ctx, d.reads, ids)
}

func (t *Tx) LoadManufacturersByIDs(ctx context.Context, ids []int64) (map[int64][]string, error) {
	return loadManufacturersByIDs(ctx, t.tx, ids)
}

func loadManufacturersByIDs(ctx context.Context, q queryer, ids []int64) (map[int64][]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make(map[int64][]string, len(ids))
	err := eachIDChunk(ids, func(chunk []int64) error {
		args := make(map[string]any, len(chunk))
		rows, err := queryContext(ctx, q, `
SELECT dm.device_id, m.name FROM manufacturers m
JOIN device_manufacturers dm ON dm.manufacturer_id = m.id
WHERE dm.device_id IN `+inList("id", chunk, args)+` ORDER BY dm.device_id, m.name`, args)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				return err
			}
			out[id] = append(out[id], name)
		}
		return rows.Err()
	})
	return out, err
}

// LoadOutgoingAnalogsByIDs — исходящие ссылки-аналоги по списку записей. Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (d *DB) LoadOutgoingAnalogsByIDs(ctx context.Context, ids []int64) (map[int64][]AnalogRow, error) {
	return loadOutgoingAnalogsByIDs(ctx, d.reads, ids)
}

func (t *Tx) LoadOutgoingAnalogsByIDs(ctx context.Context, ids []int64) (map[int64][]AnalogRow, error) {
	return loadOutgoingAnalogsByIDs(ctx, t.tx, ids)
}

func loadOutgoingAnalogsByIDs(ctx context.Context, q queryer, ids []int64) (map[int64][]AnalogRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make(map[int64][]AnalogRow, len(ids))
	err := eachIDChunk(ids, func(chunk []int64) error {
		args := make(map[string]any, len(chunk))
		rows, err := queryContext(ctx, q, `
SELECT a.device_id, a.analog_device_id, t.designation, t.system_code, a.note
FROM device_analogs a
JOIN devices t ON t.id = a.analog_device_id
WHERE a.device_id IN `+inList("id", chunk, args)+`
ORDER BY a.device_id, t.designation`, args)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var r AnalogRow
			var note sql.NullString
			if err := rows.Scan(&id, &r.TargetID, &r.Designation, &r.System, &note); err != nil {
				return err
			}
			r.Note = nullableStr(note)
			out[id] = append(out[id], r)
		}
		return rows.Err()
	})
	return out, err
}

// LoadBacklinksByIDs — встречные ссылки («кто указал запись аналогом») по
// списку записей, индекс по analog_device_id (docs/plan/02-database.md §3).
// Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (d *DB) LoadBacklinksByIDs(ctx context.Context, ids []int64) (map[int64][]BacklinkRow, error) {
	return loadBacklinksByIDs(ctx, d.reads, ids)
}

func (t *Tx) LoadBacklinksByIDs(ctx context.Context, ids []int64) (map[int64][]BacklinkRow, error) {
	return loadBacklinksByIDs(ctx, t.tx, ids)
}

func loadBacklinksByIDs(ctx context.Context, q queryer, ids []int64) (map[int64][]BacklinkRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make(map[int64][]BacklinkRow, len(ids))
	err := eachIDChunk(ids, func(chunk []int64) error {
		args := make(map[string]any, len(chunk))
		rows, err := queryContext(ctx, q, `
SELECT a.analog_device_id, a.device_id, s.kind_code, s.designation, s.system_code, a.note
FROM device_analogs a
JOIN devices s ON s.id = a.device_id
WHERE a.analog_device_id IN `+inList("id", chunk, args)+`
ORDER BY a.analog_device_id, s.designation`, args)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var r BacklinkRow
			var note sql.NullString
			if err := rows.Scan(&id, &r.SourceID, &r.Kind, &r.Designation, &r.System, &note); err != nil {
				return err
			}
			r.Note = nullableStr(note)
			out[id] = append(out[id], r)
		}
		return rows.Err()
	})
	return out, err
}

// LoadSynonymsByIDs — исторические названия записей по списку (пакетное
// чтение карточек; порядок внутри записи — как у LoadSynonyms). Повторяющиеся id входа игнорируются (учитывается первое вхождение).
func (d *DB) LoadSynonymsByIDs(ctx context.Context, ids []int64) (map[int64][]SynonymRow, error) {
	return loadSynonymsByIDs(ctx, d.reads, ids)
}

func (t *Tx) LoadSynonymsByIDs(ctx context.Context, ids []int64) (map[int64][]SynonymRow, error) {
	return loadSynonymsByIDs(ctx, t.tx, ids)
}

func loadSynonymsByIDs(ctx context.Context, q queryer, ids []int64) (map[int64][]SynonymRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make(map[int64][]SynonymRow, len(ids))
	err := eachIDChunk(ids, func(chunk []int64) error {
		args := make(map[string]any, len(chunk))
		rows, err := queryContext(ctx, q, `
SELECT device_id, designation, note, year_from, year_to, sort_order
FROM device_synonyms
WHERE device_id IN `+inList("id", chunk, args)+`
ORDER BY device_id, sort_order, designation`, args)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var r SynonymRow
			var note sql.NullString
			var yearFrom, yearTo sql.NullInt64
			if err := rows.Scan(&id, &r.Designation, &note, &yearFrom, &yearTo, &r.SortOrder); err != nil {
				return err
			}
			r.Note = nullableStr(note)
			r.YearFrom = nullableYear(yearFrom)
			r.YearTo = nullableYear(yearTo)
			out[id] = append(out[id], r)
		}
		return rows.Err()
	})
	return out, err
}

// TypeSiblingRow — запись группы типа: запись того же класса с тем же
// базовым обозначением (производное поле base — план 03 §2.6).
type TypeSiblingRow struct {
	Base        string
	ID          int64
	Kind        string
	System      string
	Designation string
}

// FindTypeSiblings — записи групп типов по списку базовых обозначений
// (пакетное чтение карточек: блок «группа типа»): соединение по полю
// base, отбор пары (класс, базовое обозначение) — вызывающим (строки
// чужого класса с совпадающей строкой base отбрасываются). Порядок —
// по обозначению внутри группы.
func (d *DB) FindTypeSiblings(ctx context.Context, bases []string) (map[string][]TypeSiblingRow, error) {
	return findTypeSiblings(ctx, d.reads, bases)
}

func (t *Tx) FindTypeSiblings(ctx context.Context, bases []string) (map[string][]TypeSiblingRow, error) {
	return findTypeSiblings(ctx, t.tx, bases)
}

func findTypeSiblings(ctx context.Context, q queryer, bases []string) (map[string][]TypeSiblingRow, error) {
	if len(bases) == 0 {
		return nil, nil
	}
	out := make(map[string][]TypeSiblingRow, len(bases))
	for start := 0; start < len(bases); start += maxInList {
		chunk := bases[start : start+min(maxInList, len(bases)-start)]
		args := make(map[string]any, len(chunk)+1)
		args["field"] = domain.FieldBase
		rows, err := queryContext(ctx, q, `
SELECT f.text_value, d.id, d.kind_code, d.system_code, d.designation
FROM device_designation_fields f
JOIN devices d ON d.id = f.device_id
WHERE f.field = @field AND f.text_value IN `+inTextList("base", chunk, args)+`
ORDER BY f.text_value, d.designation`, args)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var r TypeSiblingRow
			if err := rows.Scan(&r.Base, &r.ID, &r.Kind, &r.System, &r.Designation); err != nil {
				rows.Close()
				return nil, err
			}
			out[r.Base] = append(out[r.Base], r)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// Запись (только внутри транзакции).

// InsertDevice вставляет запись, если её нет, и возвращает id вместе
// с признаком вставки. Вставка атомарно подавляет конфликт уникальности
// (kind_code, designation): параллельный писатель (postgres — общий пул
// соединений; sqlite-писатель один) успел вставить то же обозначение —
// вставки не происходит, id перечитывается по ключу. Строка, не видная
// перечитыванию (изоляция сервера выше READ COMMITTED), — доменная
// ошибка вместо сырого ErrNoRows драйвера.
func (t *Tx) InsertDevice(ctx context.Context, kind domain.Kind, system domain.System, designation string) (int64, bool, error) {
	id, inserted, err := t.InsertIfAbsentReturningID(ctx, `
INSERT INTO devices(kind_code, system_code, designation)
VALUES (@kind, @system, @designation)`,
		map[string]any{"kind": string(kind), "system": string(system), "designation": designation})
	if err != nil {
		return 0, false, err
	}
	if inserted {
		return id, true, nil
	}
	err = t.queryRow(ctx, `
SELECT id FROM devices WHERE kind_code = @kind AND designation = @designation`,
		map[string]any{"kind": string(kind), "designation": designation}).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, domain.NewErrorf(domain.CodeInternal, domain.MsgStorageRereadMissing,
			"devices(kind = "+string(kind)+", designation = "+designation+")")
	}
	if err != nil {
		return 0, false, err
	}
	return id, false, nil
}

// RenameDevice меняет адрес и систему только при совпадении исходной
// записи. Нулевое число строк означает, что исходник успел измениться.
func (tx *Tx) RenameDevice(ctx context.Context, src *DeviceRow, designation string, system domain.System) (bool, error) {
	res, err := tx.exec(ctx, `
UPDATE devices SET designation = @new, system_code = @system, version = version + 1
WHERE id = @id AND kind_code = @kind AND designation = @old AND version = @version`,
		map[string]any{"id": src.ID, "kind": string(src.Kind), "old": src.Designation,
			"version": src.Version, "new": designation, "system": string(system)})
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// UpdateDevice сохраняет систему разбора и увеличивает версию записи.
func (tx *Tx) UpdateDevice(ctx context.Context, id int64, system domain.System) error {
	_, err := tx.exec(ctx, `UPDATE devices SET system_code = @system, version = version + 1 WHERE id = @id`,
		map[string]any{"id": id, "system": string(system)})
	return err
}

// ClearDesignationFields удаляет все поля перед повторным разбором обозначения.
func (tx *Tx) ClearDesignationFields(ctx context.Context, id int64) error {
	_, err := tx.exec(ctx, `DELETE FROM device_designation_fields WHERE device_id = @id`, map[string]any{"id": id})
	return err
}

// InsertDesignationFields записывает поля разбора обозначения; поля,
// уже существующие у записи (параллельный писатель), не затрагиваются —
// конфликт уникальности (device_id, field) подавляется атомарно. Вставка
// многострочная: число операторов не зависит от числа полей.
func (t *Tx) InsertDesignationFields(ctx context.Context, deviceID int64, fields []domain.Field) error {
	const chunk = 100 // аргументов в операторе ≤ 3·100 + 1 — в пределах лимита sqlite
	for start := 0; start < len(fields); start += chunk {
		end := min(start+chunk, len(fields))
		var sb strings.Builder
		sb.WriteString(`
INSERT INTO device_designation_fields(device_id, field, text_value, num_value)
VALUES `)
		args := make(map[string]any, (end-start)*3+1)
		args["id"] = deviceID
		for i := start; i < end; i++ {
			if i > start {
				sb.WriteString(", ")
			}
			f := fields[i]
			fmt.Fprintf(&sb, "(@id, @f%d, @t%d, @n%d)", i, i, i)
			args[fmt.Sprintf("f%d", i)] = f.Name
			if f.IsNum {
				args[fmt.Sprintf("t%d", i)] = nil
				args[fmt.Sprintf("n%d", i)] = f.Num
			} else {
				args[fmt.Sprintf("t%d", i)] = f.Text
				args[fmt.Sprintf("n%d", i)] = nil
			}
		}
		if _, err := t.exec(ctx, withOnConflict(sb.String()), args); err != nil {
			return err
		}
	}
	return nil
}

// DeleteDesignationFields удаляет именованные поля разбора записи (замена
// набора явных классификационных полей секцией fields; поля грамматики
// парсера не затрагиваются).
func (t *Tx) DeleteDesignationFields(ctx context.Context, deviceID int64, names []string) error {
	for _, name := range names {
		if _, err := t.exec(ctx,
			`DELETE FROM device_designation_fields WHERE device_id = @id AND field = @field`,
			map[string]any{"id": deviceID, "field": name}); err != nil {
			return err
		}
	}
	return nil
}

// ReplaceAttributes заменяет значения атрибутов целиком (секция attributes);
// подавление конфликтов уникальности — по строке (составной PK с lang и
// sort_order): значения, вставленные параллельным писателем в той же записи
// и не видные DELETE этого вызова, сохраняются; для text_list подавление
// также построчно — списки двух невидимых друг другу писателей могут
// перемешаться (сервис перечитывает слитое состояние в своей транзакции
// записи и этим сценарием не владеет). Форма строк — insertAttrRows.
func (t *Tx) ReplaceAttributes(ctx context.Context, deviceID int64, rows []AttrRow) error {
	if _, err := t.exec(ctx,
		`DELETE FROM device_attribute_values WHERE device_id = @id`,
		map[string]any{"id": deviceID}); err != nil {
		return err
	}
	for _, r := range rows {
		if err := t.insertAttrRows(ctx, attrTableRecord, deviceID, r); err != nil {
			return err
		}
	}
	return nil
}

// InsertVariantAttributes вставляет атрибуты исполнения после InsertVariant:
// строки нового варианта пусты (DELETE не нужен — замена набора исполнений
// пересоздаёт варианты целиком, старые строки уходят каскадом FK);
// построчное подавление конфликтов уникальности — как у ReplaceAttributes.
func (t *Tx) InsertVariantAttributes(ctx context.Context, variantID int64, rows []AttrRow) error {
	for _, r := range rows {
		if err := t.insertAttrRows(ctx, attrTableVariant, variantID, r); err != nil {
			return err
		}
	}
	return nil
}

// attrTable — операторы вставки строк значений атрибутов одного владельца
// (запись либо исполнение): тексты и варианты по языкам — по строке на
// элемент, скаляры — одна строка.
type attrTable struct {
	text, scalar string
}

var (
	attrTableRecord = attrTable{
		text: `
INSERT INTO device_attribute_values(device_id, attribute_code, lang, text_value, sort_order)
VALUES (@id, @code, @lang, @text, @pos)`,
		scalar: `
INSERT INTO device_attribute_values(device_id, attribute_code, lang, text_value, num_value, bool_value)
VALUES (@id, @code, @lang, @text, @num, @bool)`,
	}
	attrTableVariant = attrTable{
		text: `
INSERT INTO device_variant_attribute_values(variant_id, attribute_code, lang, text_value, sort_order)
VALUES (@id, @code, @lang, @text, @pos)`,
		scalar: `
INSERT INTO device_variant_attribute_values(variant_id, attribute_code, lang, text_value, num_value, bool_value)
VALUES (@id, @code, @lang, @text, @num, @bool)`,
	}
)

// insertAttrRows вставляет значение атрибута одного владельца: Texts —
// список строк без языка (по строке на элемент, sort_order — порядок
// списка; пустой список — строк нет); Localized — варианты по языкам
// (ltext — один элемент, ltext_list — список; длины списков по языкам не
// связаны); скалярные типы — одна строка с sort_order 0 и пустым lang.
func (t *Tx) insertAttrRows(ctx context.Context, table attrTable, ownerID int64, r AttrRow) error {
	insertText := func(lang string, text string, pos int) error {
		_, err := t.InsertIfAbsent(ctx, table.text, map[string]any{
			"id": ownerID, "code": r.Attribute, "lang": lang, "text": text, "pos": pos,
		})
		return err
	}
	switch {
	case r.Localized != nil:
		for _, v := range r.Localized {
			texts := v.Texts
			if texts == nil && v.Text != nil {
				texts = []string{*v.Text}
			}
			for i, s := range texts {
				if err := insertText(v.Lang, s, i); err != nil {
					return err
				}
			}
		}
		return nil
	case r.Texts != nil:
		for i, s := range r.Texts {
			if err := insertText("", s, i); err != nil {
				return err
			}
		}
		return nil
	}
	var text, num, b any
	if r.Text != nil {
		text = *r.Text
	}
	if r.Num != nil {
		num = *r.Num
	}
	if r.Bool != nil {
		b = boolInt(*r.Bool)
	}
	_, err := t.InsertIfAbsent(ctx, table.scalar, map[string]any{
		"id": ownerID, "code": r.Attribute, "lang": "", "text": text, "num": num, "bool": b,
	})
	return err
}

// DeleteTypeGroupValues удаляет данные типа в целом (variant_id NULL)
// по группе каталога — замена секции группы.
func (t *Tx) DeleteTypeGroupValues(ctx context.Context, deviceID int64, groupCode string) error {
	_, err := t.exec(ctx, `
DELETE FROM parameter_values
WHERE device_id = @id AND variant_id IS NULL
  AND parameter_code IN (SELECT code FROM parameters WHERE group_code = @group)`,
		map[string]any{"id": deviceID, "group": groupCode})
	return err
}

// InsertValues вставляет значения параметров в контексте типа (variantID =
// nil) либо исполнения; порядок среза — sort_order. Значения без условий
// идут многострочной вставкой (id строк не нужен), значения с условиями —
// построчно (id нужен для условий), условия одного значения — одной
// многострочной вставкой.
func (t *Tx) InsertValues(ctx context.Context, deviceID int64, variantID *int64, values []ParamValue) error {
	plain := make([]int, 0, len(values))
	for i, v := range values {
		if len(v.Conditions) == 0 {
			plain = append(plain, i)
		}
	}
	if err := t.insertPlainValues(ctx, deviceID, variantID, values, plain); err != nil {
		return err
	}
	for i, v := range values {
		if len(v.Conditions) == 0 {
			continue
		}
		id, err := t.insertValueRow(ctx, deviceID, variantID, v, i)
		if err != nil {
			return err
		}
		if err := t.insertValueConditions(ctx, id, v.Conditions); err != nil {
			return err
		}
	}
	return nil
}

// insertPlainValues — многострочная вставка значений без условий по списку
// их индексов (чанки ограничивают число аргументов оператора).
func (t *Tx) insertPlainValues(ctx context.Context, deviceID int64, variantID *int64,
	values []ParamValue, idx []int) error {
	const chunk = 50 // аргументов в операторе ≤ 6·50 + 2 — в пределах лимита sqlite
	for start := 0; start < len(idx); start += chunk {
		end := min(start+chunk, len(idx))
		var sb strings.Builder
		sb.WriteString(`
INSERT INTO parameter_values(device_id, variant_id, parameter_code,
    value_exact, value_min, value_max, value_text, sort_order)
VALUES `)
		args := make(map[string]any, (end-start)*6+2)
		args["device"] = deviceID
		args["variant"] = variantID
		for j := start; j < end; j++ {
			if j > start {
				sb.WriteString(", ")
			}
			i := idx[j]
			v := values[i]
			fmt.Fprintf(&sb, "(@device, @variant, @p%d, @e%d, @m%d, @x%d, @t%d, @s%d)", i, i, i, i, i, i)
			args[fmt.Sprintf("p%d", i)] = v.Parameter
			args[fmt.Sprintf("e%d", i)] = optValue(v.Exact)
			args[fmt.Sprintf("m%d", i)] = optValue(v.Min)
			args[fmt.Sprintf("x%d", i)] = optValue(v.Max)
			args[fmt.Sprintf("t%d", i)] = optValue(v.Text)
			args[fmt.Sprintf("s%d", i)] = i
		}
		if _, err := t.exec(ctx, sb.String(), args); err != nil {
			return err
		}
	}
	return nil
}

// insertValueRow — одно значение с возвратом сгенерированного id (метод
// диалекта — план 02 §4).
func (t *Tx) insertValueRow(ctx context.Context, deviceID int64, variantID *int64,
	v ParamValue, sort int) (int64, error) {
	return t.InsertReturningID(ctx, `
INSERT INTO parameter_values(device_id, variant_id, parameter_code,
    value_exact, value_min, value_max, value_text, sort_order)
VALUES (@device, @variant, @code, @exact, @min, @max, @text, @sort)`,
		map[string]any{
			"device": deviceID, "variant": variantID, "code": v.Parameter,
			"exact": optValue(v.Exact), "min": optValue(v.Min), "max": optValue(v.Max),
			"text": optValue(v.Text), "sort": sort,
		})
}

// insertValueConditions — условия одного значения одной многострочной
// вставкой.
func (t *Tx) insertValueConditions(ctx context.Context, id int64, conds []Cond) error {
	var sb strings.Builder
	sb.WriteString(`
INSERT INTO parameter_value_conditions(parameter_value_id, condition_code, value)
VALUES `)
	args := make(map[string]any, len(conds)*2+1)
	args["id"] = id
	for j, c := range conds {
		if j > 0 {
			sb.WriteString(", ")
		}
		fmt.Fprintf(&sb, "(@id, @c%d, @v%d)", j, j)
		args[fmt.Sprintf("c%d", j)] = c.Code
		args[fmt.Sprintf("v%d", j)] = c.Value
	}
	_, err := t.exec(ctx, sb.String(), args)
	return err
}

// optValue — значение-указатель как аргумент вставки: nil — NULL.
func optValue[T any](v *T) any {
	if v == nil {
		return nil
	}
	return *v
}

// DeleteVariants удаляет исполнения записи вместе с их значениями (каскад
// FK parameter_values.variant_id).
func (t *Tx) DeleteVariants(ctx context.Context, deviceID int64) error {
	_, err := t.exec(ctx,
		`DELETE FROM device_variants WHERE device_id = @id`,
		map[string]any{"id": deviceID})
	return err
}

// InsertVariant вставляет исполнение и возвращает его id.
func (t *Tx) InsertVariant(ctx context.Context, deviceID int64, label string, sortOrder int) (int64, error) {
	return t.InsertReturningID(ctx, `
INSERT INTO device_variants(device_id, label, sort_order)
VALUES (@id, @label, @sort)`,
		map[string]any{"id": deviceID, "label": nilIfEmpty(label), "sort": sortOrder})
}

// ReplaceManufacturers заменяет список производителей целиком: связи
// пересоздаются, недостающие строки manufacturers создаются, производители
// этого устройства, оставшиеся без единой связи, удаляются (адресная
// чистка сирот — только затронутые заменой строки: полный анти-джойн
// растущей таблицы на каждую замену делал импорт квадратичным; индекс
// idx_dm_manufacturer держит проверку «без связей» точечной). Создание
// строки производителя атомарно подавляет конфликт уникальности имени:
// параллельный писатель успел вставить то же имя — id перечитывается
// по имени.
func (t *Tx) ReplaceManufacturers(ctx context.Context, deviceID int64, names []string) error {
	old, err := t.manufacturersOf(ctx, deviceID)
	if err != nil {
		return err
	}
	if _, err := t.exec(ctx,
		`DELETE FROM device_manufacturers WHERE device_id = @id`,
		map[string]any{"id": deviceID}); err != nil {
		return err
	}
	linked := make(map[int64]bool, len(names))
	for _, name := range names {
		mid, err := t.manufacturerID(ctx, name)
		if err != nil {
			return err
		}
		linked[mid] = true
		if _, err := t.InsertIfAbsent(ctx, `
INSERT INTO device_manufacturers(device_id, manufacturer_id)
VALUES (@id, @mid)`,
			map[string]any{"id": deviceID, "mid": mid}); err != nil {
			return err
		}
	}
	candidates := make([]int64, 0, len(old))
	for _, mid := range old {
		if !linked[mid] {
			candidates = append(candidates, mid)
		}
	}
	return t.deleteOrphanManufacturers(ctx, candidates)
}

// manufacturersOf возвращает производителей записи до замены связей —
// кандидаты адресной чистки сирот.
func (t *Tx) manufacturersOf(ctx context.Context, deviceID int64) ([]int64, error) {
	rows, err := t.query(ctx,
		`SELECT manufacturer_id FROM device_manufacturers WHERE device_id = @id`,
		map[string]any{"id": deviceID})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var mid int64
		if err := rows.Scan(&mid); err != nil {
			return nil, err
		}
		out = append(out, mid)
	}
	return out, rows.Err()
}

// manufacturerID возвращает id производителя по имени, создавая строку при
// отсутствии; конкурентное создание той же строки подавляется (проигранная
// гонка), id перечитывается по имени. Строка, не видная перечитыванием
// (изоляция сервера выше READ COMMITTED), — доменная ошибка, а не сырой
// ErrNoRows драйвера.
func (t *Tx) manufacturerID(ctx context.Context, name string) (int64, error) {
	id, inserted, err := t.InsertIfAbsentReturningID(ctx,
		`INSERT INTO manufacturers(name) VALUES (@name)`,
		map[string]any{"name": name})
	if err != nil {
		return 0, err
	}
	if inserted {
		return id, nil
	}
	err = t.queryRow(ctx,
		`SELECT id FROM manufacturers WHERE name = @name`,
		map[string]any{"name": name}).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, domain.NewErrorf(domain.CodeInternal, domain.MsgStorageRereadMissing,
			"manufacturers(name = "+name+")")
	}
	return id, err
}

// ReplaceAnalogs заменяет исходящие ссылки-аналоги целиком (встречные
// ссылки других записей не затрагиваются — D8); ссылки, вставленные
// параллельным писателем в той же записи и не видимые DELETE этого вызова,
// сохраняются.
func (t *Tx) ReplaceAnalogs(ctx context.Context, deviceID int64, targets []AnalogRow) error {
	if _, err := t.exec(ctx,
		`DELETE FROM device_analogs WHERE device_id = @id`,
		map[string]any{"id": deviceID}); err != nil {
		return err
	}
	for _, a := range targets {
		if _, err := t.InsertIfAbsent(ctx, `
INSERT INTO device_analogs(device_id, analog_device_id, note)
VALUES (@id, @target, @note)`,
			map[string]any{"id": deviceID, "target": a.TargetID, "note": nilIfEmpty(a.Note)}); err != nil {
			return err
		}
	}
	return nil
}

// ReplaceSynonyms заменяет исторические названия записи целиком (секция
// synonyms); строки, вставленные параллельным писателем в той же записи
// и не видимые DELETE этого вызова, сохраняются. kind — класс
// записи-владельца: уникальность (kind_code, designation) подкреплена БД,
// конфликт с синонимом другой записи того же класса (параллельный писатель
// postgres, чья заявка закоммитилась между проверками сервисного слоя
// и вставкой) — доменная ошибка svc_synonym_conflict_other по
// перечитыванию владельца; строка, не видная перечитыванию, — внутренняя
// ошибка storage_reread_missing (образец InsertDevice). Порядок среза —
// sort_order.
func (t *Tx) ReplaceSynonyms(ctx context.Context, deviceID int64, kind domain.Kind, rows []SynonymRow) error {
	if _, err := t.exec(ctx,
		`DELETE FROM device_synonyms WHERE device_id = @id`,
		map[string]any{"id": deviceID}); err != nil {
		return err
	}
	for _, r := range rows {
		var yearFrom, yearTo any
		if r.YearFrom != nil {
			yearFrom = *r.YearFrom
		}
		if r.YearTo != nil {
			yearTo = *r.YearTo
		}
		inserted, err := t.InsertIfAbsent(ctx, `
INSERT INTO device_synonyms(device_id, kind_code, designation, note, year_from, year_to, sort_order)
VALUES (@id, @kind, @designation, @note, @year_from, @year_to, @sort)`,
			map[string]any{
				"id": deviceID, "kind": string(kind), "designation": r.Designation,
				"note": nilIfEmpty(r.Note), "year_from": yearFrom, "year_to": yearTo,
				"sort": r.SortOrder,
			})
		if err != nil {
			return err
		}
		if inserted {
			continue
		}
		owner, err := t.FindSynonymOwner(ctx, kind, r.Designation)
		if err != nil {
			return err
		}
		if owner != nil && owner.DeviceID != deviceID {
			return domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcSynonymConflictOther, r.Designation, owner.Designation)
		}
		return domain.NewErrorf(domain.CodeInternal, domain.MsgStorageRereadMissing,
			"device_synonyms(kind_code = "+string(kind)+", designation = "+r.Designation+")")
	}
	return nil
}

// DeleteDevice удаляет запись (каскад FK по всем дочерним таблицам,
// включая обе стороны device_analogs) и чистит сирот производителей
// и источников.
func (t *Tx) DeleteDevice(ctx context.Context, deviceID int64) error {
	orphans, err := t.manufacturersOf(ctx, deviceID)
	if err != nil {
		return err
	}
	srcOrphans, err := t.sourcesOf(ctx, deviceID)
	if err != nil {
		return err
	}
	if _, err := t.exec(ctx,
		`DELETE FROM devices WHERE id = @id`,
		map[string]any{"id": deviceID}); err != nil {
		return err
	}
	if err := t.deleteOrphanManufacturers(ctx, orphans); err != nil {
		return err
	}
	return t.deleteOrphanSources(ctx, srcOrphans)
}

// DeleteDeviceByKey удаляет запись по ключу (kind_code, designation)
// в текущей транзакции и чистит сирот производителей; возвращает удалённую
// строку (nil — записи нет) — данные для события потока изменений.
// Поиск и удаление атомарны в одной транзакции: удаляется ровно найденная
// строка, конкурентное удаление того же ключа даёт nil — без «пустого»
// успеха и лишнего инкремента ревизии (TOCTOU отдельного поиска
// и удаления).
func (t *Tx) DeleteDeviceByKey(ctx context.Context, kind domain.Kind, designation string) (*DeviceRow, error) {
	return t.deleteDeviceWhere(ctx, `kind_code = @kind AND designation = @designation`,
		map[string]any{"kind": string(kind), "designation": designation})
}

// DeleteDeviceAnyKindByKey удаляет запись по обозначению без фильтра
// классом — детерминированно первая по kind_code, как FindDeviceAnyKind
// (подзапрос переносим: sqlite и postgres).
func (t *Tx) DeleteDeviceAnyKindByKey(ctx context.Context, designation string) (*DeviceRow, error) {
	return t.deleteDeviceWhere(ctx, `id = (
SELECT id FROM devices WHERE designation = @designation ORDER BY kind_code LIMIT 1)`,
		map[string]any{"designation": designation})
}

func (t *Tx) deleteDeviceWhere(ctx context.Context, cond string, args map[string]any) (*DeviceRow, error) {
	// Строка к удалению читается тем же условием, по которому удаляется:
	// событие потока изменений получает id/класс/обозначение именно той
	// строки, которая удаляется (удаление — по id найденной строки).
	dev, err := findDeviceWhere(ctx, t.tx, cond, args)
	if err != nil {
		return nil, err
	}
	if dev == nil {
		return nil, nil
	}
	// Кандидаты адресной чистки сирот — производители и источники
	// удаляемой записи, собираются до удаления (каскад FK уберёт их связи
	// вместе с записью).
	orphans, err := t.manufacturersOf(ctx, dev.ID)
	if err != nil {
		return nil, err
	}
	srcOrphans, err := t.sourcesOf(ctx, dev.ID)
	if err != nil {
		return nil, err
	}
	// Параллельное переименование могло освободить исходный адрес.
	res, err := t.exec(ctx, `DELETE FROM devices WHERE id = @id AND designation = @designation`,
		map[string]any{"id": dev.ID, "designation": dev.Designation})
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		// Конкурентное удаление той же строки между чтением и удалением.
		return nil, nil
	}
	if err := t.deleteOrphanManufacturers(ctx, orphans); err != nil {
		return nil, err
	}
	return dev, t.deleteOrphanSources(ctx, srcOrphans)
}

// findDeviceWhere читает запись по условию удаления (одно соединение
// транзакции, без LIMIT: условие ключа выбирает не более одной строки).
func findDeviceWhere(ctx context.Context, q queryer, cond string, args map[string]any) (*DeviceRow, error) {
	row := queryRowContext(ctx, q,
		`SELECT id, kind_code, system_code, designation, version FROM devices WHERE `+cond, args)
	return scanDevice(row)
}

// deleteOrphanManufacturers удаляет перечисленных производителей без
// единой связи: адресная проверка NOT EXISTS по индексу
// device_manufacturers(manufacturer_id), без полного анти-джойна таблицы.
func (t *Tx) deleteOrphanManufacturers(ctx context.Context, ids []int64) error {
	seen := make(map[int64]bool, len(ids))
	for _, mid := range ids {
		if seen[mid] {
			continue
		}
		seen[mid] = true
		if _, err := t.exec(ctx, `
DELETE FROM manufacturers
WHERE id = @id AND NOT EXISTS (
    SELECT 1 FROM device_manufacturers dm WHERE dm.manufacturer_id = @id)`,
			map[string]any{"id": mid}); err != nil {
			return err
		}
	}
	return nil
}

// CountDevices возвращает число записей (класса, если задан).
func (d *DB) CountDevices(ctx context.Context, kind domain.Kind) (int, error) {
	q := `SELECT COUNT(*) FROM devices`
	args := map[string]any{}
	if kind != "" {
		q += ` WHERE kind_code = @kind`
		args["kind"] = string(kind)
	}
	var n int
	if err := d.queryRow(ctx, q, args).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// CountDevicesByKind — числа записей по классам одним GROUP BY-запросом
// (агрегат /stats); классы без записей в результате отсутствуют.
func (d *DB) CountDevicesByKind(ctx context.Context) (map[string]int, error) {
	return countDevicesByKind(ctx, d.reads)
}

// CountDevicesByKind в текущей транзакции — согласованный агрегат /stats.
func (t *Tx) CountDevicesByKind(ctx context.Context) (map[string]int, error) {
	return countDevicesByKind(ctx, t.tx)
}

func countDevicesByKind(ctx context.Context, q queryer) (map[string]int, error) {
	rows, err := queryContext(ctx, q,
		`SELECT kind_code, COUNT(*) FROM devices GROUP BY kind_code`, nil)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck — чтение завершилось
	out := make(map[string]int)
	for rows.Next() {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			return nil, err
		}
		out[kind] = n
	}
	return out, rows.Err()
}

// CountManufacturers возвращает число строк manufacturers (контроль чистки
// сирот в тестах и диагностике).
func (d *DB) CountManufacturers(ctx context.Context) (int, error) {
	var n int
	if err := d.queryRow(ctx, `SELECT COUNT(*) FROM manufacturers`, nil).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}
