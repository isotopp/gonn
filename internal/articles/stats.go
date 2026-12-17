package articles

// DiskStats is how large the store is and what it has written. The counts
// begin with Open.
type DiskStats struct {
	// Size is the length of all files of the store in bytes, or SizeErr says
	// why it could not be read.
	Size    int64
	SizeErr error
	// Logged, Flushed and Compacted are the bytes written by commits to the
	// log, from memory to tables, and by compactions.
	Logged, Flushed, Compacted int64
	// CompactionDebt is an estimate of the bytes that compactions still have
	// to rewrite, or CompactionDebtErr says why there is none. There is none
	// while a slow or full disk holds up the list of the tables.
	CompactionDebt    uint64
	CompactionDebtErr error
}

// DiskStats reads the statistics of the store's files. It takes no lock that
// filing waits for longer than it takes to add up the tables, and it answers
// within about half a second when writes are held.
func (s *Store) DiskStats() DiskStats {
	written := s.disk.Written()
	stats := DiskStats{Logged: written.Log, Flushed: written.Flushes, Compacted: written.Compactions}
	stats.Size, stats.SizeErr = s.disk.Size()
	stats.CompactionDebt, stats.CompactionDebtErr = s.disk.CompactionDebt(s.db)
	return stats
}
