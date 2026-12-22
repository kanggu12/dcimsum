package model

// Storage is what the data takes, by kind, and how that grows.
type Storage struct {
	// At is null before the first look, which is some minutes after the first start.
	At *Millis `json:"at" doc:"When the kinds were last looked at: once a day, and when somebody asks for it."`
	// Bytes is all of the database, with what is free inside its file.
	Bytes  int64 `json:"bytes" doc:"The size of the database now."`
	Unused int64 `json:"unused" doc:"How much of it is free inside the file and used again before the file grows. Only for SQLite; a server keeps this to itself."`
	// CanCompact is for a database in a file.
	CanCompact bool          `json:"can_compact" doc:"Whether compactStorage can give what is free back to the disk."`
	Compacting bool          `json:"compacting" doc:"Whether that is at work now."`
	Kinds      []StorageKind `json:"kinds" nullable:"false" doc:"The largest first."`
	Days       []StorageDay  `json:"days" nullable:"false" doc:"The size on each day that it was looked at, the oldest first, for up to 90 days."`
	PerDay     *int64        `json:"per_day" doc:"How many bytes were added a day in the last week, or taken away below 0. Null until two days were looked at."`
	// The disk is this server's, which has the database when that is a file, and the backups in any case.
	DiskFree  int64 `json:"disk_free" doc:"What is free on the disk with the data folder."`
	DiskBytes int64 `json:"disk_bytes" doc:"The size of that disk."`
	// Backups are those in the data folder.
	Backups     int64 `json:"backups" doc:"How many copies of the database are in the data folder."`
	BackupBytes int64 `json:"backup_bytes"`
	// DaysLeft goes on from the last week.
	DaysLeft *int64 `json:"days_left" doc:"In how many days the disk is full if the data goes on growing as in the last week; null when it does not grow. What is in the daily backups is counted with it."`
}

// StorageKind is what one kind of data takes.
type StorageKind struct {
	Kind   string `json:"kind" enum:"readings,hours,runs,facts,changes,issues,alerts,audit,photos,record" doc:"readings: every reading of the graphs. hours: the lowest, average and highest of each hour. runs: the collection runs with their last output. facts: what was collected, as it is now. changes: what changed in it. issues, alerts, audit: their records. photos: photos and room pictures. record: everything else, as devices, racks and cables."`
	Rows   int64  `json:"rows" doc:"About how many rows."`
	Bytes  int64  `json:"bytes"`
	PerDay *int64 `json:"per_day" doc:"How many bytes were added a day in the last week."`
	// Setting is the one that says how long it is kept, KeepDays what it is set to.
	Setting  string `json:"setting,omitempty" doc:"The setting that says how long it is kept, for a kind that has an end."`
	KeepDays int64  `json:"keep_days,omitempty"`
}

// StorageDay is the size of the data on one day.
type StorageDay struct {
	Day   string `json:"day" format:"date"`
	Bytes int64  `json:"bytes"`
}
