//go:build wasm32 && !llgo

#include "textflag.h"

TEXT ·wasmFuncTable(SB),NOSPLIT,$0-8
	I32Const $runtime·wasmFuncEntry(SB)
	I64ExtendI32U
	Set R0
	MOVW R0, base+0(FP)
	I32Const $runtime·wasmFuncCountData(SB)
	I32Load $0
	I64ExtendI32U
	Set R0
	MOVW R0, count+4(FP)
	RET
