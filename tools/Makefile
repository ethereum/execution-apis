.PHONY: build geth clean test lint fill

build:
	go build -o rpctestgen ./cmd/rpctestgen
	go build -o speccheck ./cmd/speccheck
	go build -o specgen ./cmd/specgen

geth:
	go build -o geth github.com/ethereum/go-ethereum/cmd/geth

clean:
	rm -f ./geth ./speccheck ./rpctestgen ./specgen
	rm -fr ../tests

test:
	$(MAKE) -C .. build
	go test ./...

lint:
	gofmt -d ./
	go vet ./...
	go run honnef.co/go/tools/cmd/staticcheck ./...

fill: build geth
	./rpctestgen --bin ./geth -chain ./chain --out ../tests
