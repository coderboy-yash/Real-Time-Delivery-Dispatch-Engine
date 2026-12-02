package location

// Coalesce keeps only the newest update per rider from a batch.
//
// A batch read from Kafka can hold several updates for the same rider (a
// rider pings every 2–5 s; a slow consumer catches up in bursts). Only the
// newest position matters, so writing the older ones would be wasted work.
// "Newest" is decided by device time (RecordedAt), not by arrival order.
//
// The output keeps first-seen rider order, so results are deterministic.
func Coalesce(updates []Update) []Update {
	latest := make(map[string]int, len(updates)) // rider -> index in out
	out := make([]Update, 0, len(updates))
	for _, u := range updates {
		i, seen := latest[u.RiderID]
		if !seen {
			latest[u.RiderID] = len(out)
			out = append(out, u)
			continue
		}
		// Ties go to the later one in the batch (later Kafka offset).
		if !u.RecordedAt.Before(out[i].RecordedAt) {
			out[i] = u
		}
	}
	return out
}
