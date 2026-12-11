package napi

/*
#include "napi_go_token.h"
*/
import "C"
import (
	"runtime/cgo"
)

type FinalizeFn func(env Env, finalizeData any, finalizeHint any)

type napiFinalizeFnData struct {
	fn   FinalizeFn
	data any
}

// napiCallWrappedFinalizeFn receives handles as integers; the C trampoline in
// napi_go_token.c converts Node's void* arguments.
//
//export napiCallWrappedFinalizeFn
func napiCallWrappedFinalizeFn(
	env C.napi_env,
	finalizeDataToken, finalizeHintToken C.uintptr_t,
) {
	dataHandle := cgo.Handle(finalizeDataToken)
	hintHandle := cgo.Handle(finalizeHintToken)
	data := dataHandle.Value().(napiFinalizeFnData)
	data.fn(
		Env(env),
		data.data,
		hintHandle.Value(),
	)

	dataHandle.Delete()
	hintHandle.Delete()
}

func wrapFinalizeFnData(fn FinalizeFn, data any) cgo.Handle {
	return cgo.NewHandle(napiFinalizeFnData{
		fn:   fn,
		data: data,
	})
}
