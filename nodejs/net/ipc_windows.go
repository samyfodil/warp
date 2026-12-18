package net

import (
	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
)

func acceptIPC(r *js.Runtime, _ hostos.Net, fd int) (js.Value, error) {
	closeFd(r, fd)
	return js.Value{}, nil
}
