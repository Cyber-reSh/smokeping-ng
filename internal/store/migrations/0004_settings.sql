-- Settings changed in the interface. They win over the configuration file and the environment.
CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
