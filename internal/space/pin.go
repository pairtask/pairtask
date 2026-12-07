package space

// Equal compares the exact pin, including when it was established.
func (p Pin) Equal(q Pin) bool {
	p.JoinedAt, q.JoinedAt = p.JoinedAt.UTC(), q.JoinedAt.UTC()
	return p == q
}
