package vm

import "fmt"

type ErrIsolationMemInaccessible struct {
	VarName string
}

func (e *ErrIsolationMemInaccessible) Error() string {
	return fmt.Sprintf("replayer can not access isolation memory: %s", e.VarName)
}

type ErrPublicMemInaccessible struct {
	VarName string
}

func (e *ErrPublicMemInaccessible) Error() string {
	return fmt.Sprintf("replayer can not access public memory: %s", e.VarName)
}

type ErrActualAndOriginOutputMismatchedI64 struct {
	OrigVarName      string
	ActualOutVarName string
	OrigVal          int64
	ActualVal        int64
}

func (e *ErrActualAndOriginOutputMismatchedI64) Error() string {
	return fmt.Sprintf("replayer detect orig var %v (val: %v) and actual orig var %v (val: %v)", e.OrigVarName, e.OrigVal, e.ActualOutVarName, e.ActualVal)
}

type ErrActualAndOriginOutputMismatchedBytes struct {
	OrigVarName      string
	ActualOutVarName string
	OrigVal          []byte
	ActualVal        []byte
}

func (e *ErrActualAndOriginOutputMismatchedBytes) Error() string {
	return fmt.Sprintf("replayer detect orig var %v (val: %v) and actual orig var %v (val: %v)", e.OrigVarName, e.OrigVal, e.ActualOutVarName, e.ActualVal)
}

type ErrBlockRecordMismatched struct {
	Ran       Block
	Actual    Block
	LabelSign int64
}

func (e *ErrBlockRecordMismatched) Error() string {
	return fmt.Sprintf("replayer detect ran %v and actual %v (label sign: %v)", e.Ran, e.Actual, e.LabelSign)
}

type ErrVerifyRS struct {
	FunName string
	Idx     int8
	Err     error
}

func (e *ErrVerifyRS) Error() string {
	return fmt.Sprintf("replayer verify fun %v idx %d, failed %v", e.FunName, e.Idx, e.Err)
}
