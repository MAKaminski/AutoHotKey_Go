.PHONY: build test vet tidy clean

EXE := GenesysToolbar.exe

build:
	go build -v -o $(EXE) .

test:
	go test -v ./...

vet:
	go vet ./...

tidy:
	go mod tidy

clean:
	go clean
	$(RM) $(EXE)
