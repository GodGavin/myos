package mod66

var orderCode = 1

func init() { orderCode = orderCode*10 + 2 }
func init() { orderCode = orderCode*10 + 3 }

func Run() int {
	if orderCode == 123 {
		return 42
	}
	return 0
}
