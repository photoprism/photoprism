package entity

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"

	"gorm.io/gorm/schema"
)

func init() {
	schema.RegisterSerializer("bytes", bytesSerializer{})
}

// bytesSerializer reads and writes a field of bytes, such as json.RawMessage. SQLite returns a value as text if it was
// written as such, whatever the type of the column is, which could not be read otherwise.
type bytesSerializer struct{}

// Scan sets the field to a copy of the stored value, or to nil if it is NULL.
func (bytesSerializer) Scan(ctx context.Context, field *schema.Field, dst reflect.Value, value any) error {
	var b sql.Null[[]byte]

	if err := b.Scan(value); err != nil {
		return err
	}

	field.ReflectValueOf(ctx, dst).SetBytes(b.V)

	return nil
}

// Value returns the bytes to be stored, or NULL if the field is nil.
func (bytesSerializer) Value(_ context.Context, _ *schema.Field, _ reflect.Value, value any) (any, error) {
	rv := reflect.ValueOf(value)

	if rv.Kind() != reflect.Slice || rv.Type().Elem().Kind() != reflect.Uint8 {
		return nil, fmt.Errorf("%T is not a slice of bytes", value)
	} else if rv.IsNil() {
		return nil, nil
	}

	return rv.Bytes(), nil
}
