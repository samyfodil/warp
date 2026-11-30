package runtime

func init() {
	modFn("math", "sumprod", mathSumprodFn)
}
