Name := fast-delete
Executable := $(Name)
ifeq ($(OS),Windows_NT)
Executable := $(Name).exe
endif

.PHONY: run test bench build gui linux windows cross

run:
	go run .

test:
	go test ./...
	go vet ./...

bench:
	go test -run '^$$' -bench . -benchmem

build:
	go build -trimpath -ldflags "-s -w" -o $(Executable) .

gui:
	powershell -NoProfile -ExecutionPolicy Bypass -File build-gui.ps1

linux:
	GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o $(Name)-linux-amd64 .

windows:
	GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o $(Name)-windows-amd64.exe .

cross: linux windows
