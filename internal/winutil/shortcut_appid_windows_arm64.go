//go:build windows && arm64

package winutil

// PROPVARIANT is 24 bytes on 64-bit Windows, ARM64 included. This needs
// its own file: the _amd64.go filename suffix excludes that file from
// ARM64 builds no matter what its build tag says, which left ARM64
// without the constant and unbuildable.
const propVariantSize = 24
