package entity

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/pkg/dsn"
)

// bytesTest is a table with a column that is read and written by bytesSerializer.
type bytesTest struct {
	ID   uint            `gorm:"primaryKey;autoIncrement:false;"`
	Data json.RawMessage `gorm:"type:bytes;size:64;serializer:bytes;"`
}

func TestBytesSerializer(t *testing.T) {
	db := UnscopedDb()

	require.NoError(t, db.Migrator().DropTable(&bytesTest{}))
	require.NoError(t, db.AutoMigrate(&bytesTest{}))
	t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(&bytesTest{})) })

	rows := []bytesTest{{ID: 1, Data: json.RawMessage(`{"a":"\x00 東京"}`)}, {ID: 2, Data: json.RawMessage{}}, {ID: 3}, {ID: 4, Data: json.RawMessage("4")}}
	require.NoError(t, db.Create(&rows).Error)

	t.Run("RoundTrip", func(t *testing.T) {
		var found []bytesTest

		require.NoError(t, db.Order("id").Find(&found).Error)
		assert.Equal(t, rows, found)

		var null []uint

		require.NoError(t, db.Model(&bytesTest{}).Where("data IS NULL").Pluck("id", &null).Error)
		assert.Equal(t, []uint{3}, null)
	})
	t.Run("Update", func(t *testing.T) {
		require.NoError(t, db.Model(&bytesTest{ID: 4}).Updates(bytesTest{Data: json.RawMessage("5")}).Error)

		var found bytesTest

		require.NoError(t, db.Take(&found, 4).Error)
		assert.Equal(t, "5", string(found.Data))
	})
	t.Run("OtherTypes", func(t *testing.T) {
		if DbDialect() != dsn.DialectSQLite {
			t.Skip("other databases convert values to the type of the column")
		}

		for value, want := range map[any]string{`{"a":1}`: `{"a":1}`, 7: "7", 1.5: "1.5"} {
			require.NoError(t, db.Exec("UPDATE bytes_tests SET data = ? WHERE id = 4", value).Error)

			var found bytesTest

			require.NoError(t, db.Take(&found, 4).Error)
			assert.Equal(t, want, string(found.Data))
		}
	})
	t.Run("Copies", func(t *testing.T) {
		// A driver may use the memory of a value for the next row.
		var found bytesTest

		stmt := &gorm.Statement{DB: db}
		value := []byte("first")

		require.NoError(t, stmt.Parse(&found))
		require.NoError(t, bytesSerializer{}.Scan(t.Context(), stmt.Schema.LookUpField("data"), reflect.ValueOf(&found).Elem(), value))
		copy(value, "other")
		assert.Equal(t, "first", string(found.Data))
	})
	t.Run("InvalidField", func(t *testing.T) {
		_, err := bytesSerializer{}.Value(t.Context(), nil, reflect.Value{}, "text")
		assert.Error(t, err)
	})
}
