package convert

// Call calls a func variable declared in another file.
func Call() int {
	return f()
}

// P is a pointer to array type.
type P *[2]int
