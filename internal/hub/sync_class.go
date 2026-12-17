package hub

// SyncClass is err's sync class (Sync*), for a log line: a fixed token,
// never the error's text. Inbound session ends use it, so "other" no
// longer stands for every cause.
func SyncClass(err error) string {
	if err == nil {
		return "none"
	}
	return classifySync(err)
}
