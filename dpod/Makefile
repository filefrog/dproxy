IMAGE   ?= filefrog/dpod
VERSION ?= 4
PORT    ?= 8080

.PHONY: build run image push clean

# Build a local static binary (web assets embedded).
build:
	CGO_ENABLED=0 go build -trimpath \
	  -ldflags "-s -w -X main.Version=$(VERSION)" -o dpod .

# Run it locally on $(PORT). Simulate the edge with:
#   curl -H 'Host: dpod.example.com' \
#        -H 'X-Forwarded-For: 203.0.113.42' \
#        -H 'X-Forwarded-Proto: https' \
#        -H 'X-Real-IP: 203.0.113.42' \
#        http://127.0.0.1:$(PORT)/dpod.json
run: build
	DPOD_LISTEN=:$(PORT) ./dpod

image:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE):$(VERSION) -t $(IMAGE):latest .

push: image
	docker push $(IMAGE):$(VERSION)
	docker push $(IMAGE):latest

clean:
	rm -f dpod
