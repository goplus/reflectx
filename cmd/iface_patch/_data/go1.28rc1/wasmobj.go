//go:build ignore

package wasm

import (
	"cmd/internal/obj"
	"cmd/internal/objabi"
	"internal/buildcfg"
)

// On wasm code PCs are even. On wasm32 ordinary handles can be odd;
// bit 31 is free because handles index a table of four-byte entries.
const IfaceFuncvalBit = 1

func unwrapIfaceFuncvalPC(p *obj.Prog, appendp func(*obj.Prog, obj.As, ...obj.Addr) *obj.Prog) *obj.Prog {
	if !objabi.EnableIfaceFuncval {
		return p
	}
	tag := int64(IfaceFuncvalBit)
	load := obj.As(AI64Load)
	if buildcfg.GOARCH == "wasm32" {
		tag = 1 << 31
		load = AI64Load32U
	}
	p = appendp(p, ASet, regAddr(REG_RET0))
	p = appendp(p, AGet, regAddr(REG_RET0))
	p = appendp(p, AI64Const, constAddr(tag))
	p = appendp(p, AI64And)
	p = appendp(p, AI32WrapI64)
	p = appendp(p, AIf)
	p = appendp(p, AGet, regAddr(REG_RET0))
	p = appendp(p, AI64Const, constAddr(^tag))
	p = appendp(p, AI64And)
	if buildcfg.GOARCH == "wasm32" {
		// The payload holds the aligned closure address shifted right one bit.
		p = appendp(p, AI64Const, constAddr(1))
		p = appendp(p, AI64Shl)
	}
	p = appendp(p, ASet, regAddr(REG_CTXT))
	p = appendp(p, AGet, regAddr(REG_CTXT))
	p = appendp(p, AI32WrapI64)
	p = appendp(p, load, constAddr(0))
	p = appendp(p, ASet, regAddr(REG_RET0))
	p = appendp(p, AEnd)
	p = appendp(p, AGet, regAddr(REG_RET0))
	return p
}
