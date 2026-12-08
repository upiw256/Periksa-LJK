package template

import (
	"database/sql"
	"encoding/json"
	"fmt"
)

func InstallBundled(db *sql.DB) error {
	definition, err := LoadBundled()
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(definition)
	if err != nil {
		return fmt.Errorf("encode bundled template: %w", err)
	}
	_, err = db.Exec(`INSERT INTO templates(name, version, source_file, definition_json)
		VALUES(?, ?, ?, ?) ON CONFLICT(name, version) DO UPDATE SET
		source_file=excluded.source_file, definition_json=excluded.definition_json`,
		definition.Name, definition.Version, definition.SourceFile, string(encoded))
	if err != nil {
		return fmt.Errorf("install bundled template: %w", err)
	}
	return nil
}
