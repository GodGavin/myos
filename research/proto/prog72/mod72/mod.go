package mod72

import "time"

var saved *time.Time

func Save() {
	t := time.Unix(1700000000, 0).UTC()
	saved = &t
}

func Run() int {
	if saved == nil {
		return 0
	}
	return saved.Year()
}
