package napi

/*
#include <stdlib.h>
#include "napi_go_token.h"
*/
import "C"

import (
	"fmt"
	"runtime"
	"runtime/cgo"
	"sync"
	"unsafe"
)

type NapiGoInstanceData struct {
	UserData      any
	CallbackData  NapiGoInstanceCallbackData
	AsyncWorkData NapiGoInstanceAsyncWorkData
}

type NapiGoInstanceCallbackData struct {
	CallbackMap NapiGoInstanceCallbackMap
	NextID      NapiGoCallbackID
	Lock        sync.RWMutex
}

type NapiGoCallbackID int

type NapiGoInstanceCallbackMap map[NapiGoCallbackID]*NapiGoCallbackMapEntry

type NapiGoCallbackMapEntry struct {
	Callback Callback
	ID       NapiGoCallbackID
}

// A function owns this handle until its finalizer runs, independently of the
// environment's instance-data finalizer order.
type callbackRegistration struct {
	owner *NapiGoInstanceCallbackData
	id    NapiGoCallbackID
}

type NapiGoAsyncWorkID int

type NapiGoInstanceAsyncWorkData struct {
	AsyncWorkMap NapiGoInstanceAsyncWorkMap
	NextID       NapiGoAsyncWorkID
	Lock         sync.RWMutex
}

type NapiGoInstanceAsyncWorkMap map[NapiGoAsyncWorkID]*NapiGoAsyncWorkMapEntry

type NapiGoAsyncWorkMapEntry struct {
	Execute  AsyncExecuteCallback
	Complete AsyncCompleteCallback
	ID       NapiGoAsyncWorkID
}

type InstanceDataProvider interface {
	GetUserData() any
	SetUserData(userData any)

	GetCallbackData() CallbackDataProvider
	GetAsyncWorkData() AsyncWorkDataProvider
}

type CallbackDataProvider interface {
	CreateCallback(env Env, name string, cb Callback) (Value, Status)
	GetCallback(id NapiGoCallbackID) *NapiGoCallbackMapEntry
	DeleteCallback(id NapiGoCallbackID)
}

type AsyncWorkDataProvider interface {
	CreateAsyncWork(
		env Env,
		asyncResource, asyncResourceName Value,
		execute AsyncExecuteCallback,
		complete AsyncCompleteCallback,
	) (AsyncWork, Status)
	GetAsyncWork(id NapiGoAsyncWorkID) *NapiGoAsyncWorkMapEntry
	DeleteAsyncWork(id NapiGoAsyncWorkID)
}

var _ InstanceDataProvider = &NapiGoInstanceData{}
var _ CallbackDataProvider = &NapiGoInstanceCallbackData{}
var _ AsyncWorkDataProvider = &NapiGoInstanceAsyncWorkData{}

const (
	maxStackTraceSize = 8192
)

func InitializeInstanceData(env Env) Status {
	return setInstanceData(env, &NapiGoInstanceData{})
}

//export DeleteInstanceData
func DeleteInstanceData(
	env C.napi_env,
	finalizeData C.uintptr_t,
) {
	instanceDataHandle := cgo.Handle(finalizeData)
	instanceDataHandle.Delete()
}

//export DeleteCallbackData
func DeleteCallbackData(
	cEnv C.napi_env,
	finalizeData C.uintptr_t,
) {
	handle := cgo.Handle(finalizeData)
	registration := handle.Value().(callbackRegistration)
	registration.owner.DeleteCallback(registration.id)
	handle.Delete()
}

//export ExecuteCallback
func ExecuteCallback(
	cEnv C.napi_env,
	cInfo C.napi_callback_info,
) C.napi_value {
	env := Env(cEnv)
	defer func() {
		err := recover()
		if err != nil {
			fmt.Printf("napi.ExecuteCallback: Recovered from panic: %s\n", err)
			reportStackTrace()

			msg := "unknown error"
			if err, ok := err.(error); ok {
				msg = err.Error()
			}
			ThrowError(env, "", msg)
		}
	}()

	var token C.uintptr_t
	status := Status(C.napiGoGetCallbackToken(cEnv, cInfo, &token))

	if status != StatusOK {
		panic(StatusError(status))
	}

	registration := cgo.Handle(token).Value().(callbackRegistration)
	callbackData := registration.owner.GetCallback(registration.id)

	info := CallbackInfo(cInfo)
	result := callbackData.Callback(env, info)
	return C.napi_value(result)
}

//export ExecuteAsyncExecuteCallback
func ExecuteAsyncExecuteCallback(cEnv C.napi_env, cData C.uintptr_t) {
	env := Env(cEnv)
	defer func() {
		err := recover()
		if err != nil {
			fmt.Printf(
				"napi.ExecuteAsyncExecuteCallback: Recovered from panic: %s\n",
				err,
			)
			reportStackTrace()

			msg := "unknown error"
			if err, ok := err.(error); ok {
				msg = err.Error()
			}
			ThrowError(env, "", msg)
		}
	}()

	instanceData, status := getInstanceData(env)
	if status != StatusOK {
		panic(StatusError(status))
	}

	id := NapiGoAsyncWorkID(cData)
	asyncWorkData := instanceData.GetAsyncWorkData().GetAsyncWork(id)
	asyncWorkData.Execute(env)
}

//export ExecuteAsyncCompleteCallback
func ExecuteAsyncCompleteCallback(
	cEnv C.napi_env,
	cStatus C.napi_status,
	cData C.uintptr_t,
) {
	env := Env(cEnv)
	defer func() {
		err := recover()
		if err != nil {
			fmt.Printf(
				"napi.ExecuteAsyncExecuteCallback: Recovered from panic: %s\n",
				err,
			)
			reportStackTrace()

			msg := "unknown error"
			if err, ok := err.(error); ok {
				msg = err.Error()
			}
			ThrowError(env, "", msg)
		}
	}()

	instanceData, status := getInstanceData(env)
	if status != StatusOK {
		panic(StatusError(status))
	}

	id := NapiGoAsyncWorkID(cData)
	asyncWorkData := instanceData.GetAsyncWorkData().GetAsyncWork(id)
	asyncWorkData.Complete(env, Status(cStatus))
}

func getInstanceDataHandle(env Env) (cgo.Handle, Status) {
	var token C.uintptr_t
	status := Status(C.napiGoGetInstanceToken(C.napi_env(env), &token))

	if status != StatusOK || token == 0 {
		return cgo.Handle(0), status
	}

	return cgo.Handle(token), status
}

func getInstanceData(env Env) (InstanceDataProvider, Status) {
	handle, status := getInstanceDataHandle(env)
	if status != StatusOK || handle == 0 {
		return nil, status
	}

	return handle.Value().(InstanceDataProvider), status
}

func setInstanceData(env Env, data *NapiGoInstanceData) Status {
	// check if an existing handle is already set, and clean it up if so
	// (napi won't invoke the finalizer if overwriting instance data)
	handle, status := getInstanceDataHandle(env)
	if status != StatusOK {
		return status
	}

	dataHandle := cgo.NewHandle(data)
	status = Status(C.napiGoSetInstanceToken(
		C.napi_env(env),
		C.uintptr_t(dataHandle),
	))
	if status != StatusOK {
		dataHandle.Delete()
	} else if handle != 0 {
		handle.Delete()
	}
	return status
}

func reportStackTrace() {
	stackTraceBuf := make([]byte, maxStackTraceSize)
	stackTraceSz := runtime.Stack(stackTraceBuf, false)
	fmt.Printf("%s\n", string(stackTraceBuf[:stackTraceSz]))
}

func (d *NapiGoInstanceData) GetUserData() any {
	return d.UserData
}

func (d *NapiGoInstanceData) SetUserData(userData any) {
	d.UserData = userData
}

func (d *NapiGoInstanceData) GetCallbackData() CallbackDataProvider {
	return &d.CallbackData
}

func (d *NapiGoInstanceData) GetAsyncWorkData() AsyncWorkDataProvider {
	return &d.AsyncWorkData
}

func (d *NapiGoInstanceCallbackData) CreateCallback(
	env Env,
	name string,
	cb Callback,
) (Value, Status) {
	d.Lock.Lock()
	defer d.Lock.Unlock()

	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))

	callbackState := d.insert(cb)
	handle := cgo.NewHandle(callbackRegistration{owner: d, id: callbackState.ID})
	token := C.uintptr_t(handle)

	var result Value
	status := Status(C.napiGoCreateFunction(
		C.napi_env(env),
		cname,
		C.size_t(len([]byte(name))),
		token,
		(*C.napi_value)(unsafe.Pointer(&result)),
	))

	if status == StatusOK {
		status = Status(C.napiGoAddCallbackFinalizer(
			C.napi_env(env),
			C.napi_value(result),
			token,
		))
	}
	if status != StatusOK {
		delete(d.CallbackMap, callbackState.ID)
		handle.Delete()
		// A function without a finalizer must never escape to the caller.
		return nil, status
	}

	return result, status
}

func (d *NapiGoInstanceCallbackData) GetCallback(
	id NapiGoCallbackID,
) *NapiGoCallbackMapEntry {
	d.Lock.RLock()
	defer d.Lock.RUnlock()
	return d.CallbackMap[id]
}

func (d *NapiGoInstanceCallbackData) DeleteCallback(id NapiGoCallbackID) {
	d.Lock.Lock()
	defer d.Lock.Unlock()
	delete(d.CallbackMap, id)
}

func (d *NapiGoInstanceCallbackData) insert(
	cb Callback,
) *NapiGoCallbackMapEntry {
	// callers are expected to lock

	if d.CallbackMap == nil {
		d.CallbackMap = NapiGoInstanceCallbackMap{}
	}

	for {
		id := d.NextID
		d.NextID++

		if d.CallbackMap[id] == nil {
			result := &NapiGoCallbackMapEntry{
				Callback: cb,
				ID:       id,
			}
			d.CallbackMap[id] = result
			return result
		}
	}
}

func (d *NapiGoInstanceAsyncWorkData) CreateAsyncWork(
	env Env,
	asyncResource, asyncResourceName Value,
	execute AsyncExecuteCallback,
	complete AsyncCompleteCallback,
) (AsyncWork, Status) {
	d.Lock.Lock()
	defer d.Lock.Unlock()

	asyncWorkState := d.insert(execute, complete)

	result := AsyncWork{
		ID: asyncWorkState.ID,
	}
	status := Status(C.napiGoCreateAsyncWork(
		C.napi_env(env),
		C.napi_value(asyncResource),
		C.napi_value(asyncResourceName),
		C.uintptr_t(asyncWorkState.ID),
		(*C.napi_async_work)(unsafe.Pointer(&result.Handle)),
	))
	if status != StatusOK {
		delete(d.AsyncWorkMap, asyncWorkState.ID)
		return AsyncWork{}, status
	}

	return result, status
}

func (d *NapiGoInstanceAsyncWorkData) GetAsyncWork(
	id NapiGoAsyncWorkID,
) *NapiGoAsyncWorkMapEntry {
	d.Lock.RLock()
	defer d.Lock.RUnlock()
	return d.AsyncWorkMap[id]
}

func (d *NapiGoInstanceAsyncWorkData) DeleteAsyncWork(id NapiGoAsyncWorkID) {
	d.Lock.Lock()
	defer d.Lock.Unlock()
	delete(d.AsyncWorkMap, id)
}

func (d *NapiGoInstanceAsyncWorkData) insert(
	execute AsyncExecuteCallback,
	complete AsyncCompleteCallback,
) *NapiGoAsyncWorkMapEntry {
	// callers are expected to lock

	if d.AsyncWorkMap == nil {
		d.AsyncWorkMap = NapiGoInstanceAsyncWorkMap{}
	}

	for {
		id := d.NextID
		d.NextID++

		if d.AsyncWorkMap[id] == nil {
			result := &NapiGoAsyncWorkMapEntry{
				Execute:  execute,
				Complete: complete,
				ID:       id,
			}
			d.AsyncWorkMap[id] = result
			return result
		}
	}
}
