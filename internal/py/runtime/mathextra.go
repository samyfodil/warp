package runtime

func lazyInit37() {
	modFn("math", "sumprod", mathSumprodFn)
}

func init() { lazyInits = append(lazyInits, lazyInit37) }
