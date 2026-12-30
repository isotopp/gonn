package storage

import "fmt"

// MetabufUsage says how much room a metabuf has, and how fast it is used. The size by
// what is written in a day is how long it keeps articles.
type MetabufUsage struct {
	Name string
	// Size is what the records in its active buffers can fill, in bytes.
	Size int64
	// Written is how much the records of articles took that were stored since the
	// start of gonn.
	Written int64
}

// Usage returns that of each metabuf, in the order of the configuration. It takes no
// lock that a filing holds for long.
func (m *Manager) Usage() []MetabufUsage {
	active := m.Active()
	usage := make([]MetabufUsage, len(active.Config.Metabufs))
	for i, metabuf := range active.Config.Metabufs {
		usage[i].Name = metabuf.Name
		for _, member := range active.activeMembers(metabuf.Name) {
			_, data := active.Buffers[member].Fill()
			usage[i].Size += data
		}
		if m.rotation != nil { // Fixed has none.
			usage[i].Written = m.rotation.turn(metabuf.Name).written.Load()
		}
	}
	return usage
}

// SizeSeries and WrittenSeries name what the metrics and their history have of a
// metabuf: MetabufUsage.Size, and Written as a counter. A name of a metabuf has no
// character that needs an escape.
func SizeSeries(metabuf string) string {
	return fmt.Sprintf("gonn_metabuf_size_bytes{metabuf=%q}", metabuf)
}

func WrittenSeries(metabuf string) string {
	return fmt.Sprintf("gonn_metabuf_written_bytes_total{metabuf=%q}", metabuf)
}
