// Package icall provides static function entries for interface dispatch.
package icall

//go:generate icall_gen -o ./icall512/icall.go -size 512
//go:generate icall_gen -o ./icall1024/icall.go -size 1024
//go:generate icall_gen -o ./icall2048/icall.go -size 2048
//go:generate icall_gen -o ./icall4096/icall.go -size 4096
//go:generate icall_gen -o ./icall8192/icall.go -size 8192
//go:generate icall_gen -o ./icall10240/icall.go -size 10240
//go:generate icall_gen -o ./icall20480/icall.go -size 20480
