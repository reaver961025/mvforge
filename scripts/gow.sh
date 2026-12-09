#!/bin/bash
# gow.sh — wrapper del toolchain Go del workspace (go-distro), con el
# módulo-cache y GOPATH compartidos para compilar sin red.
export GOROOT=/home/z/my-project/tools/go-distro/go
export PATH=$GOROOT/bin:$PATH
export GOPATH=/home/z/go
export GOMODCACHE=/home/z/my-project/tools/gocache/mod
export GOFLAGS=-mod=vendor
export GOTOOLCHAIN=local
exec go "$@"
