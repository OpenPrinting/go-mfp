// MFP - Miulti-Function Printers and scanners toolkit
// CPython binding.
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// Python->Go callbacks

package cpython

import (
	"fmt"
	"reflect"
	"runtime/cgo"
	"unsafe"

	"github.com/OpenPrinting/go-mfp/internal/assert"
)

// #include "cpython.h"
//
// void callbackDestroy(PyObject *self);
// PyObject *callbackCall(PyObject *self, PyObject *args);
import "C"

// callbackFunc is the Go function called from callback
type callbackFunc func(args pyObject) pyObject

var callbackCapsuleName = C.CString("go.function")

var callbackObjectType = reflect.TypeOf((*Object)(nil))

// callback implements Python->Go callbacks
type callback struct {
	py       *Python        // interpreter that owns the callback
	def      *C.PyMethodDef // Python method definition
	function reflect.Value  // Go function to be called
}

// newCallback creates a new callback.
//
// function must be a Go function with arguments convertible from Python
// positional values and return no value, one value, or one value plus error.
// Supported argument types are bool, signed and unsigned integers, floats,
// complex numbers, strings, slices, arrays, maps with supported key and value
// types, and *Object.
func newCallback(py *Python, name string, function any) *callback {
	rv := reflect.ValueOf(function)
	rt := rv.Type()
	assert.Must(rt.Kind() == reflect.Func)
	if rt.IsVariadic() {
		return nil
	}
	for i := 0; i < rt.NumIn(); i++ {
		if !callbackArgTypeSupported(rt.In(i)) {
			return nil
		}
	}

	// Check types of return values.
	//
	// We only accept functions that:
	//   - returns no value
	//   - returns a single value
	//   - returns a single value plus error
	switch {
	case rt.NumOut() <= 1:
	case rt.NumOut() == 2 && rt.Out(1).Implements(reflectErrorType):
	default:
		return nil
	}

	// Create callback structure
	sz := C.size_t(unsafe.Sizeof(C.PyMethodDef{}))
	def := (*C.PyMethodDef)(C.malloc(sz))

	def.ml_name = C.CString(name)
	def.ml_meth = C.PyCFunction(C.callbackCall)
	def.ml_flags = C.METH_VARARGS

	cb := &callback{
		py:       py,
		def:      def,
		function: reflect.ValueOf(function),
	}

	return cb
}

func callbackArgTypeSupported(t reflect.Type) bool {
	return callbackArgTypeSupportedSeen(t, make(map[reflect.Type]bool))
}

func callbackArgTypeSupportedSeen(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	defer delete(seen, t)

	if t == callbackObjectType {
		return true
	}
	switch t.Kind() {
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128,
		reflect.String:
		return true
	case reflect.Slice, reflect.Array:
		return callbackArgTypeSupportedSeen(t.Elem(), seen)
	case reflect.Map:
		return t.Key().Comparable() &&
			callbackArgTypeSupportedSeen(t.Key(), seen) &&
			callbackArgTypeSupportedSeen(t.Elem(), seen)
	default:
		return false
	}
}

// object creates Python object for the callback.
// This function requires pyGate to be acquired by the caller.
func (cb *callback) object(gate pyGate) (pyObject, error) {
	// Wrap callback into the PyCapsule_Type
	handle := cgo.NewHandle(cb)
	capsule, err := gate.makeCapsule(
		unsafe.Pointer(&handle), callbackCapsuleName,
		C.PyCapsule_Destructor(C.callbackDestroy))
	if err != nil {
		handle.Delete()
		return nil, err
	}

	// Create PyCFunction_Type
	cfunction, err := gate.makeCfunction(cb.def, capsule)
	if err != nil {
		C.py_obj_unref(capsule)
	}

	return cfunction, nil
}

// call performs Python->Go call
func (cb *callback) call(args pyObject) (pyObject, error) {
	rt := cb.function.Type()
	// Acquire pyGate
	gate, err := cb.py.gate()
	if err != nil {
		return nil, err
	}
	defer gate.release()

	argCount, err := gate.length(args)
	if err != nil {
		return nil, err
	}
	if argCount != rt.NumIn() {
		return nil, fmt.Errorf("callback expects %d arguments, got %d", rt.NumIn(), argCount)
	}
	callArgs := make([]reflect.Value, argCount)
	for i := 0; i < argCount; i++ {
		pyarg, err := gate.getTupleItem(args, i)
		if err != nil {
			return nil, err
		}
		callArgs[i], err = cb.convertArg(gate, pyarg, rt.In(i))
		gate.unref(pyarg)
		if err != nil {
			return nil, err
		}
	}

	// Call the function. Translate returned values
	ret := cb.function.Call(callArgs)
	switch len(ret) {
	case 0:
		// No return value
		return cb.py.pyNone, nil

	case 2:
		// Returns value and error
		if errValue := ret[1].Interface(); errValue != nil {
			return nil, errValue.(error)
		}
		fallthrough

	case 1:
		// Single return value
		return cb.py.newPyObject(gate, ret[0].Interface())
	}

	return nil, nil
}

func (cb *callback) convertArg(gate pyGate, obj pyObject, t reflect.Type) (reflect.Value, error) {
	if t == callbackObjectType {
		return reflect.ValueOf(newObjectFromPython(cb.py, gate, obj)), nil
	}

	value := reflect.New(t).Elem()
	switch t.Kind() {
	case reflect.Bool:
		if obj == cb.py.pyTrue {
			value.SetBool(true)
			return value, nil
		}
		if obj == cb.py.pyFalse {
			value.SetBool(false)
			return value, nil
		}
		return reflect.Value{}, gate.decodeError(obj, "bool")

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := gate.decodeExactInt64(obj)
		if err != nil {
			return reflect.Value{}, err
		}
		if value.OverflowInt(n) {
			return reflect.Value{}, ErrOverflow{fmt.Sprint(n)}
		}
		value.SetInt(n)

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := gate.decodeExactUint64(obj)
		if err != nil {
			return reflect.Value{}, err
		}
		if value.OverflowUint(n) {
			return reflect.Value{}, ErrOverflow{fmt.Sprint(n)}
		}
		value.SetUint(n)

	case reflect.Float32, reflect.Float64:
		n, err := gate.decodeExactFloat(obj)
		if err != nil {
			return reflect.Value{}, err
		}
		if value.OverflowFloat(n) {
			return reflect.Value{}, fmt.Errorf("%v overflows %s", n, t)
		}
		value.SetFloat(n)

	case reflect.Complex64, reflect.Complex128:
		n, err := gate.decodeExactComplex(obj)
		if err != nil {
			return reflect.Value{}, err
		}
		if value.OverflowComplex(n) {
			return reflect.Value{}, fmt.Errorf("%v overflows %s", n, t)
		}
		value.SetComplex(n)

	case reflect.String:
		n, err := gate.decodeUnicode(obj)
		if err != nil {
			return reflect.Value{}, err
		}
		value.SetString(n)

	case reflect.Slice, reflect.Array:
		return cb.convertSequenceArg(gate, obj, t)

	case reflect.Map:
		return cb.convertMapArg(gate, obj, t)
	default:
		return reflect.Value{}, gate.decodeError(obj, t.String())
	}
	return value, nil
}

func (cb *callback) convertSequenceArg(gate pyGate, obj pyObject, t reflect.Type) (reflect.Value, error) {
	if t.Elem().Kind() == reflect.Uint8 && (gate.isBytes(obj) || gate.isByteArray(obj)) {
		items, err := gate.decodeBytes(obj)
		if err != nil {
			return reflect.Value{}, err
		}
		if t.Kind() == reflect.Array && len(items) != t.Len() {
			return reflect.Value{}, fmt.Errorf("cannot convert sequence of length %d to %s", len(items), t)
		}
		var value reflect.Value
		if t.Kind() == reflect.Slice {
			value = reflect.MakeSlice(t, len(items), len(items))
		} else {
			value = reflect.New(t).Elem()
		}
		for i, item := range items {
			value.Index(i).SetUint(uint64(item))
		}
		return value, nil
	}

	if !gate.isSeq(obj) {
		return reflect.Value{}, gate.decodeError(obj, t.String())
	}
	length, err := gate.length(obj)
	if err != nil {
		return reflect.Value{}, err
	}
	if t.Kind() == reflect.Array && length != t.Len() {
		return reflect.Value{}, fmt.Errorf("cannot convert sequence of length %d to %s", length, t)
	}

	var value reflect.Value
	if t.Kind() == reflect.Slice {
		value = reflect.MakeSlice(t, length, length)
	} else {
		value = reflect.New(t).Elem()
	}
	for i := 0; i < length; i++ {
		item, err := gate.getSeqItem(obj, i)
		if err != nil {
			return reflect.Value{}, err
		}
		converted, err := cb.convertArg(gate, item, t.Elem())
		gate.unref(item)
		if err != nil {
			return reflect.Value{}, fmt.Errorf("cannot convert %s element %d: %w", t, i, err)
		}
		value.Index(i).Set(converted)
	}
	return value, nil
}

func (cb *callback) convertMapArg(gate pyGate, obj pyObject, t reflect.Type) (reflect.Value, error) {
	if !gate.isDict(obj) {
		return reflect.Value{}, gate.decodeError(obj, t.String())
	}
	keys, err := gate.keys(obj)
	if err != nil {
		return reflect.Value{}, err
	}
	defer gate.unref(keys)

	length, err := gate.length(keys)
	if err != nil {
		return reflect.Value{}, err
	}
	value := reflect.MakeMapWithSize(t, length)
	for i := 0; i < length; i++ {
		pyKey, err := gate.getSeqItem(keys, i)
		if err != nil {
			return reflect.Value{}, err
		}
		key, err := cb.convertArg(gate, pyKey, t.Key())
		if err != nil {
			gate.unref(pyKey)
			return reflect.Value{}, fmt.Errorf("cannot convert %s key %d: %w", t, i, err)
		}
		pyValue, err := gate.getitem(obj, pyKey)
		gate.unref(pyKey)
		if err != nil {
			return reflect.Value{}, err
		}
		item, err := cb.convertArg(gate, pyValue, t.Elem())
		gate.unref(pyValue)
		if err != nil {
			return reflect.Value{}, fmt.Errorf("cannot convert %s value %d: %w", t, i, err)
		}
		value.SetMapIndex(key, item)
	}
	return value, nil
}

// Delete is the callback destructor.
func (cb *callback) Delete() {
	C.free(unsafe.Pointer(cb.def.ml_name))
	C.free(unsafe.Pointer(cb.def))
}

// callbackDestroy wraps callback.Delete into the C-callable function.
//
//export callbackDestroy
func callbackDestroy(capsule pyObject) {
	p := C.py_capsule_get_ptr(capsule, callbackCapsuleName)
	if p != nil {
		handle := *(*cgo.Handle)(p)
		cb := handle.Value().(*callback)
		cb.Delete()
		handle.Delete()
	}
}

// callbackCall wraps callback.call into the C-callable function.
//
//export callbackCall
func callbackCall(capsule, args pyObject) pyObject {
	p := C.py_capsule_get_ptr(capsule, callbackCapsuleName)
	if p != nil {
		handle := *(*cgo.Handle)(p)
		cb := handle.Value().(*callback)
		pyobj, err := cb.call(args)
		if err != nil {
			callbackSetError(err)
		}
		return pyobj
	}
	return nil
}

// callbackSetError reports error to the Python side by
// raising Python exception
func callbackSetError(err error) {
	except := Except("")
	msg := ""

	if err2, ok := err.(ErrPython); ok {
		except, msg = err2.except, err2.msg
	} else {
		msg = err.Error()
	}

	cmsg := C.CString(msg)
	C.py_set_err(except.object(), cmsg)
	C.free(unsafe.Pointer(cmsg))
}
