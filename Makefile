IMAGE ?= filefrog/dproxy
TAG ?= 4

.PHONY: build latest push test dpod dpod-push

build: dpod
	docker build -t $(IMAGE):$(TAG) .
	docker run --rm --entrypoint= $(IMAGE):$(TAG) nginx -v

# dpod (Proof of Deployment) — built alongside dproxy, tagged to match.
dpod:
	$(MAKE) -C dpod image VERSION=$(TAG)

latest:
	docker pull nginx
push: dpod-push
	docker push $(IMAGE):$(TAG)
dpod-push:
	$(MAKE) -C dpod push VERSION=$(TAG)

# Hermetic unit tests: every executable tests/test-* script. No nginx/docker needed.
test:
	@ran=0; \
	for t in tests/test-*; do \
	  [ -x "$$t" ] || continue; \
	  ran=1; \
	  echo "== $$t =="; \
	  "$$t" || exit 1; \
	done; \
	[ "$$ran" = 1 ] || { echo "no tests found under t/"; exit 1; }; \
	echo "all tests passed"
