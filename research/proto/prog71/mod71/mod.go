package mod71

import "time"

func Run() int {
	t := time.Unix(1700000000, 0).UTC()
	return t.Year() + t.Day() + t.Hour() + t.Minute() + t.Second()
}
