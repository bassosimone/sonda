sonda_plugins = \
	sonda-etld \
	sonda-measured \
	sonda-scand \
	sondactl

.PHONY: all
all: sonda $(sonda_plugins)

.PHONY: clean
clean:
	rm -f sonda $(sonda_plugins)

.PHONY: sonda
sonda:
	go build -v .

.PHONY: $(sonda_plugins)
$(sonda_plugins):
	go build -v ./cmd/$@
