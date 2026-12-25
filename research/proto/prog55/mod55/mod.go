package mod55

type myErr struct{}

func (myErr) Error() string { return "E" }

func Run() int {
	var e error = myErr{}
	return len(e.Error())
}
