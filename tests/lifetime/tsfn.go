package main

/*
#include <node/node_api.h>
void fail_next(int stage);
*/
import "C"

import (
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/akshayganeshen/napi-go"
	"github.com/akshayganeshen/napi-go/entry"
)

var tsfnCollected int32

func newTsfnPayload() *payload {
	p := &payload{}
	p.bytes[0] = 42
	runtime.SetFinalizer(p, func(*payload) { atomic.AddInt32(&tsfnCollected, 1) })
	return p
}

func tsfnName(env napi.Env) napi.Value {
	name, status := napi.CreateStringUtf8(env, "lifetime-tsfn")
	check(status)
	return name
}

func noopTsfnFinalize(napi.Env, any, any) {}

// growStack forces the calling goroutine's stack to grow, so the next GC asks
// to shrink it. A shrink while a handle sits in a Go pointer-typed slot is the
// "invalid pointer found on stack" crash.
//
//go:noinline
func growStack(depth int) byte {
	var buf [1024]byte
	buf[depth%len(buf)] = byte(depth)
	if depth == 0 {
		return buf[0]
	}
	return growStack(depth-1) + buf[depth%len(buf)]
}

// tsfnStress calls a threadsafe function from several goroutines while stacks
// grow and shrink under continuous GC. Each call's data must arrive intact and
// be released after the call.
func tsfnStress(env napi.Env, info napi.CallbackInfo) napi.Value {
	const goroutines, calls = 8, 375
	const total = goroutines * calls

	promise, status := napi.CreatePromise(env)
	check(status)

	var received int32
	var tsfn napi.ThreadsafeFunction
	tsfn, status = napi.CreateThreadsafeFunction(
		env, nil, nil, tsfnName(env), 0, 1,
		nil, noopTsfnFinalize,
		nil, func(env napi.Env, _ napi.Value, _ any, data any) {
			if data.(*payload).bytes[0] != 42 {
				panic("threadsafe function data corrupted")
			}
			if atomic.AddInt32(&received, 1) == total {
				check(napi.ReleaseThreadsafeFunction(tsfn))
				check(napi.ResolveDeferred(env, promise.Deferred, number(env, total)))
			}
		},
	)
	check(status)

	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				runtime.GC()
			}
		}
	}()

	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < calls; i++ {
				growStack(64)
				check(napi.CallThreadsafeFunction(tsfn, newTsfnPayload()))
			}
		}()
	}
	go func() {
		wg.Wait()
		close(stop)
	}()

	return promise.Value
}

// tsfnFailures checks that failed creation releases the context and finalize
// hint, and that a failed call releases its data. Each releases one payload.
func tsfnFailures(env napi.Env, info napi.CallbackInfo) napi.Value {
	C.fail_next(5)
	tsfn, status := napi.CreateThreadsafeFunction(
		env, nil, nil, tsfnName(env), 0, 1,
		newTsfnPayload(), noopTsfnFinalize,
		newTsfnPayload(), func(napi.Env, napi.Value, any, any) {},
	)
	if status != napi.StatusGenericFailure || tsfn != nil {
		panic("threadsafe function creation failure was not reported")
	}

	tsfn, status = napi.CreateThreadsafeFunction(
		env, nil, nil, tsfnName(env), 0, 1,
		nil, noopTsfnFinalize,
		nil, func(napi.Env, napi.Value, any, any) {
			panic("a failed call must not reach the call-js callback")
		},
	)
	check(status)
	C.fail_next(4)
	if napi.CallThreadsafeFunction(tsfn, newTsfnPayload()) != napi.StatusGenericFailure {
		panic("threadsafe function call failure was not reported")
	}
	check(napi.ReleaseThreadsafeFunction(tsfn))

	return number(env, 3)
}

// tsfnAbortQueued queues calls, then aborts the function before the event loop
// runs them. Node then finalizes the function, which deletes the context
// handle, and drains the queue with a NULL env. Queued calls must release their
// data without reading the deleted context or reaching user code. The context
// and each queued call release one payload.
func tsfnAbortQueued(env napi.Env, info napi.CallbackInfo) napi.Value {
	const queued = 50

	tsfn, status := napi.CreateThreadsafeFunction(
		env, nil, nil, tsfnName(env), 0, 1,
		nil, noopTsfnFinalize,
		newTsfnPayload(), func(napi.Env, napi.Value, any, any) {
			panic("an aborted call must not reach the call-js callback")
		},
	)
	check(status)
	for i := 0; i < queued; i++ {
		check(napi.CallThreadsafeFunction(tsfn, newTsfnPayload()))
	}
	// The package exposes only napi_tsfn_release, which runs queued calls.
	check(napi.Status(C.napi_release_threadsafe_function(
		C.napi_threadsafe_function(tsfn),
		C.napi_tsfn_abort,
	)))

	return number(env, queued+1)
}

func init() {
	entry.Export("tsfnStress", tsfnStress)
	entry.Export("tsfnFailures", tsfnFailures)
	entry.Export("tsfnAbortQueued", tsfnAbortQueued)
	entry.Export("tsfnCollect", func(env napi.Env, info napi.CallbackInfo) napi.Value {
		runtime.GC()
		return number(env, atomic.LoadInt32(&tsfnCollected))
	})
}
