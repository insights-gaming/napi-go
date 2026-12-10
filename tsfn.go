package napi

/*
#include "napi_go_token.h"
*/
import "C"

import (
	"runtime/cgo"
	"unsafe"
)

type TsfnCallJsFn func(env Env, jsCallback Value, context any, data any)

type tsfnContext struct {
	realFn      TsfnCallJsFn
	realContext any
}

//export napiCallWrappedTsfnCallJsFn
func napiCallWrappedTsfnCallJsFn(
	env C.napi_env,
	jsCallback C.napi_value,
	contextToken, dataToken C.uintptr_t,
) {
	dataHandle := cgo.Handle(dataToken)

	// Node passes a NULL env for calls still queued when the function is
	// finalized. The finalizer has already deleted the context handle, so only
	// release this call's data.
	if env == nil {
		dataHandle.Delete()
		return
	}

	context := cgo.Handle(contextToken).Value().(tsfnContext)
	context.realFn(
		Env(env),
		Value(jsCallback),
		context.realContext,
		dataHandle.Value(),
	)

	dataHandle.Delete()
}

type tsfnFinalizeData struct {
	realFn   FinalizeFn
	realData any
}

func tsfnFinalize(env Env, finalizeData any, finalizeHint any) {
	data := finalizeData.(tsfnFinalizeData)
	data.realFn(env, data.realData, finalizeHint.(tsfnContext).realContext)
}

func CreateThreadsafeFunction(
	env Env,
	fn Value,
	asyncResource, asyncResourceName Value,
	maxQueueSize, initialThreadCount int,
	threadFinalizeFnHint any, threadFinalizeFn FinalizeFn,
	context any, callJsFn TsfnCallJsFn,
) (ThreadsafeFunction, Status) {
	finalizeData := wrapFinalizeFnData(tsfnFinalize, tsfnFinalizeData{
		realFn:   threadFinalizeFn,
		realData: threadFinalizeFnHint,
	})
	contextHandle := cgo.NewHandle(tsfnContext{
		realFn:      callJsFn,
		realContext: context,
	})

	var result ThreadsafeFunction
	status := Status(C.napiGoCreateTsfn(
		C.napi_env(env),
		C.napi_value(fn),
		C.napi_value(asyncResource),
		C.napi_value(asyncResourceName),
		C.size_t(maxQueueSize),
		C.size_t(initialThreadCount),
		C.uintptr_t(finalizeData),
		C.uintptr_t(contextHandle),
		(*C.napi_threadsafe_function)(unsafe.Pointer(&result)),
	))
	if status != StatusOK {
		// Node keeps neither token and never runs the finalizer when creation
		// fails.
		finalizeData.Delete()
		contextHandle.Delete()
	}
	return result, status
}

// CallThreadsafeFunction defaults to blocking call mode
func CallThreadsafeFunction(
	fn ThreadsafeFunction,
	data any,
	blocking ...bool,
) Status {
	var callMode C.napi_threadsafe_function_call_mode = C.napi_tsfn_blocking
	if len(blocking) > 0 && !blocking[0] {
		callMode = C.napi_tsfn_nonblocking
	}

	dataHandle := cgo.NewHandle(data)
	status := Status(C.napiGoCallTsfn(
		C.napi_threadsafe_function(fn),
		C.uintptr_t(dataHandle),
		callMode,
	))
	if status != StatusOK {
		// Node queues the data only on success, so the call-js callback that
		// would delete the handle never runs.
		dataHandle.Delete()
	}
	return status
}

func AcquireThreadsafeFunction(fn ThreadsafeFunction) Status {
	return Status(C.napi_acquire_threadsafe_function(
		C.napi_threadsafe_function(fn),
	))
}

func ReleaseThreadsafeFunction(
	fn ThreadsafeFunction,
) Status {
	return Status(C.napi_release_threadsafe_function(
		C.napi_threadsafe_function(fn),
		C.napi_tsfn_release,
	))
}
