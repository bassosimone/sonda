sonda_libexec = \
	sonda-etld \
	sonda-measured \
	sonda-scand \
	sondactl

.PHONY: all
all: sonda $(sonda_libexec)

.PHONY: clean
clean:
	rm -f ./sonda
	cd ./dist/systemd/usr/libexec/sonda && rm -f $(sonda_libexec)

.PHONY: sonda
sonda:
	go build -v -o ./sonda .

.PHONY: $(sonda_libexec)
$(sonda_libexec):
	go build -v -o ./dist/systemd/usr/libexec/sonda/$@ ./cmd/$@
