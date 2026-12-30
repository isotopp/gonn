package admissionstate

// String names the kind in the messages of the tests.
func (k StoreKind) String() string {
	switch k {
	case StoreCycbuff:
		return "cycbuff"
	case StoreArticles:
		return "articles"
	case StoreMetadata:
		return "metadata"
	case StoreQueue:
		return "queue"
	default:
		return "unknown"
	}
}
