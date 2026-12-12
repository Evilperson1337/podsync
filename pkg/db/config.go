package db

// Config configures the database location and, optionally, low-level BadgerDB tuning.
type Config struct {
	// Dir is a directory to keep database files
	Dir    string        `toml:"dir" doc:"Database directory. Defaults to a \"db\" directory next to the configuration file."`
	Badger *BadgerConfig `toml:"badger" doc:"Advanced BadgerDB tuning; usually not needed."`
	// ManagementFile is the SQLite file for management state: users, sessions, and imported settings.
	ManagementFile string `toml:"management_file" doc:"Management database file (users, sessions, imported settings). Defaults to management.db in the directory that holds dir."`
}
