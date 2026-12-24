package core

import (
	"context"
	"fmt"
	"reflect"

	"gorm.io/gorm/schema"
)

// rawJSONSerializer stores the json.RawMessage columns of a run.
//
// json.RawMessage has no sql.Scanner, so database/sql can only fill it from a
// []byte. pgx hands a text column back as a string, and the scan fails — for the
// whole query: one queued run with params was enough to stop every worker from
// claiming anything. The other drivers return []byte, which is why only postgres
// showed it, and why a jsonb column did not.
//
// GORM's own "json" serializer also accepts both, but it parses the value on the
// way in and out. A row that is not valid JSON would then fail the poll exactly
// like the bug above, instead of failing the one run that owns it.
type rawJSONSerializer struct{}

// The registry is GORM's and global, but this is written once, before any schema
// can be parsed. The alternative, a field type of our own with Scan and Value,
// would change the exported type of JobRun.Params and JobRun.Result.
func init() { schema.RegisterSerializer("mine_core_raw_json", rawJSONSerializer{}) }

// Scan implements schema.SerializerInterface.
func (rawJSONSerializer) Scan(ctx context.Context, field *schema.Field, dst reflect.Value, dbValue any) error {
	var raw []byte
	switch v := dbValue.(type) {
	case nil:
	case string:
		raw = []byte(v)
	case []byte:
		raw = append(raw, v...) // the driver may reuse its buffer
	default:
		return fmt.Errorf("column %s: cannot read %T as JSON", field.DBName, dbValue)
	}
	field.ReflectValueOf(ctx, dst).SetBytes(raw)
	return nil
}

// Value implements schema.SerializerInterface. It writes a string, not []byte:
// text, json and jsonb columns all accept one, under every pgx query mode.
func (rawJSONSerializer) Value(_ context.Context, field *schema.Field, _ reflect.Value, fieldValue any) (any, error) {
	v := reflect.ValueOf(fieldValue)
	if v.Kind() != reflect.Slice || v.Type().Elem().Kind() != reflect.Uint8 {
		return nil, fmt.Errorf("column %s: cannot store %T as JSON", field.DBName, fieldValue)
	}
	if v.Len() == 0 {
		return nil, nil
	}
	return string(v.Bytes()), nil
}
