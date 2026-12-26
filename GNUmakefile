sonda_plugins = \
	sonda-etld \
	sonda-measured \
	sonda-scand \
	sondactl

.PHONY: all
all: sonda $(sonda_plugins)

.PHONY: clean
clean:
	cd ./dist/systemd/usr/libexec/sonda && rm -f sonda $(sonda_plugins)

.PHONY: sonda
sonda:
	go build -v -o ./dist/systemd/usr/libexec/sonda/sonda .

.PHONY: $(sonda_plugins)
$(sonda_plugins):
	go build -v -o ./dist/systemd/usr/libexec/sonda/$@ ./cmd/$@
