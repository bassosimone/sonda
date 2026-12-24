#!/bin/bash
# Build deps: git, go, dpkg-deb, lintian.
set -euo pipefail

# Debian policy wants 0755 directories; `install -d` applies the build
# user's umask to the intermediate directories it creates.
umask 022

cd "$(dirname "$(dirname "$(readlink -f "$0")")")"
ver="$(git describe --tags | sed 's/^v//')~$(date -u +%Y%m%d%H%M%S)-1"
stage="$(mktemp -d)"
chmod 755 "$stage"

# TODO(bassosimone): correct only for amd64 and arm64
arch="$(go env GOARCH)"

set -x

# Build the binaries.
#
# -buildmode=pie yields a PIE so the kernel can randomize the load
# address (ASLR); sonda runs unattended as a network client, so opt
# into hardening.
#
# CGO_ENABLED=0 keeps libc out (see the Debian packaging design doc).
export CGO_ENABLED=0
install -d "$stage/usr/bin"
install -m755 ./dist/unix/bin/sonda "$stage/usr/bin/sonda"

install -d "$stage/usr/libexec/sonda"
ldflags_buildcfg="github.com/bassosimone/sonda/internal/buildcfg"

go build -buildmode=pie -ldflags="-s -w -X $ldflags_buildcfg.Version=$ver" \
	-o "$stage/usr/libexec/sonda/sonda" .
chmod 755 "$stage/usr/libexec/sonda/sonda"

go build -buildmode=pie -ldflags="-s -w -X $ldflags_buildcfg.Version=$ver" \
	-o "$stage/usr/libexec/sonda/sonda-etl-ptnop-archive" ./cmd/sonda-etl-ptnop-archive
chmod 755 "$stage/usr/libexec/sonda/sonda-etl-ptnop-archive"

go build -buildmode=pie -ldflags="-s -w -X $ldflags_buildcfg.Version=$ver" \
	-o "$stage/usr/libexec/sonda/sonda-etl-ptnop-prom" ./cmd/sonda-etl-ptnop-prom
chmod 755 "$stage/usr/libexec/sonda/sonda-etl-ptnop-prom"

go build -buildmode=pie -ldflags="-s -w -X $ldflags_buildcfg.Version=$ver" \
	-o "$stage/usr/libexec/sonda/sonda-etld" ./cmd/sonda-etld
chmod 755 "$stage/usr/libexec/sonda/sonda-etld"

go build -buildmode=pie -ldflags="-s -w -X $ldflags_buildcfg.Version=$ver" \
	-o "$stage/usr/libexec/sonda/sonda-measure-ptnop" ./cmd/sonda-measure-ptnop
chmod 755 "$stage/usr/libexec/sonda/sonda-measure-ptnop"

go build -buildmode=pie -ldflags="-s -w -X $ldflags_buildcfg.Version=$ver" \
	-o "$stage/usr/libexec/sonda/sonda-measured" ./cmd/sonda-measured
chmod 755 "$stage/usr/libexec/sonda/sonda-measured"

go build -buildmode=pie -ldflags="-s -w -X $ldflags_buildcfg.Version=$ver" \
	-o "$stage/usr/libexec/sonda/sonda-scan" ./cmd/sonda-scan
chmod 755 "$stage/usr/libexec/sonda/sonda-scan"

go build -buildmode=pie -ldflags="-s -w -X $ldflags_buildcfg.Version=$ver" \
	-o "$stage/usr/libexec/sonda/sonda-spool-gc" ./cmd/sonda-spool-gc
chmod 755 "$stage/usr/libexec/sonda/sonda-spool-gc"

go build -buildmode=pie -ldflags="-s -w -X $ldflags_buildcfg.Version=$ver" \
	-o "$stage/usr/libexec/sonda/sonda-spool-run" ./cmd/sonda-spool-run
chmod 755 "$stage/usr/libexec/sonda/sonda-spool-run"

# Install manpages.
install -d "$stage/usr/share/man/man1"
sed -e "s/@VERSION@/$ver/g" -e "s/@DATE@/$(date -u +%Y-%m-%d)/g" \
    dist/unix/usr/share/man/man1/sonda.1 > "$stage/usr/share/man/man1/sonda.1"
gzip -9n "$stage/usr/share/man/man1/sonda.1"
chmod 644 "$stage/usr/share/man/man1/sonda.1.gz"

install -d "$stage/usr/share/man/man8"
sed -e "s/@VERSION@/$ver/g" -e "s/@DATE@/$(date -u +%Y-%m-%d)/g" \
    dist/unix/usr/share/man/man8/sonda-etld.8 > "$stage/usr/share/man/man8/sonda-etld.8"
gzip -9n "$stage/usr/share/man/man8/sonda-etld.8"
chmod 644 "$stage/usr/share/man/man8/sonda-etld.8.gz"

sed -e "s/@VERSION@/$ver/g" -e "s/@DATE@/$(date -u +%Y-%m-%d)/g" \
    dist/unix/usr/share/man/man8/sonda-measured.8 > "$stage/usr/share/man/man8/sonda-measured.8"
gzip -9n "$stage/usr/share/man/man8/sonda-measured.8"
chmod 644 "$stage/usr/share/man/man8/sonda-measured.8.gz"

# Install systemd units.
install -d "$stage/usr/lib/systemd/system"
install -m 644 dist/unix/usr/lib/systemd/system/sonda-etl-ptnop-archive.service "$stage/usr/lib/systemd/system/"
install -m 644 dist/unix/usr/lib/systemd/system/sonda-etl-ptnop-prom.service "$stage/usr/lib/systemd/system/"
install -m 644 dist/unix/usr/lib/systemd/system/sonda-etld.service "$stage/usr/lib/systemd/system/"
install -m 644 dist/unix/usr/lib/systemd/system/sonda-measured.service "$stage/usr/lib/systemd/system/"
install -m 644 dist/unix/usr/lib/systemd/system/sonda-scan.service "$stage/usr/lib/systemd/system/"
install -m 644 dist/unix/usr/lib/systemd/system/sonda-scan.timer "$stage/usr/lib/systemd/system/"
install -m 644 dist/unix/usr/lib/systemd/system/sonda-spool-gc.service "$stage/usr/lib/systemd/system/"
install -m 644 dist/unix/usr/lib/systemd/system/sonda-spool-gc.timer "$stage/usr/lib/systemd/system/"
install -m 644 dist/unix/usr/lib/systemd/system/system-sonda.slice "$stage/usr/lib/systemd/system/"

# Install config files.
install -d "$stage/etc/sonda/scan"
install -m 644 dist/unix/etc/sonda/scan/*.yml "$stage/etc/sonda/scan/"
install -m 644 dist/unix/etc/sonda/config.toml "$stage/etc/sonda"

# Install copyright.
install -d "$stage/usr/share/doc/sonda"
install -m 644 dist/debian/copyright "$stage/usr/share/doc/sonda/"

# Install lintian overrides.
install -d "$stage/usr/share/lintian/overrides"
install -m 644 dist/debian/lintian-overrides "$stage/usr/share/lintian/overrides/sonda"

# Install the `/usr/share/sonda/plugins` directory.
install -d "$stage/usr/share/sonda/plugins"
for p in dist/unix/usr/share/sonda/plugins/*.txt; do
	install -m 644 "$p" "$stage/usr/share/sonda/plugins"
done

# Install `tmpfiles.d` files configuration.
install -d "$stage/usr/lib/tmpfiles.d"
install -m 644 dist/unix/usr/lib/tmpfiles.d/sonda.conf "$stage/usr/lib/tmpfiles.d"

# Install control file with substitutions.
#
# Note: binary control files do not allow comments: strip them.
install -d "$stage/DEBIAN"
sed -e "s/@VERSION@/$ver/g" -e "s/@ARCH@/$arch/g" -e '/^#/d' \
    dist/debian/control > "$stage/DEBIAN/control"

# Install maintainer scripts.
install -m 755 dist/debian/postinst "$stage/DEBIAN/"
install -m 755 dist/debian/postrm "$stage/DEBIAN/"
install -m 755 dist/debian/prerm "$stage/DEBIAN/"

# Declare conffiles so dpkg preserves local edits on upgrade.
cat > "$stage/DEBIAN/conffiles" <<'CONFFILES'
/etc/sonda/scan/dns_https.yml
/etc/sonda/scan/dns_udp.yml
/etc/sonda/scan/https_lite.yml
/etc/sonda/scan/https_page.yml
/etc/sonda/scan/https_speed.yml
/etc/sonda/config.toml
CONFFILES
chmod 644 "$stage/DEBIAN/conffiles"

# Generate md5sums of every shipped file (everything outside DEBIAN/).
# Paths are filesystem-relative without a leading slash, per dpkg format.
( cd "$stage" && find . -type f -not -path './DEBIAN/*' -printf '%P\n' \
  | xargs -r md5sum > DEBIAN/md5sums )
chmod 644 "$stage/DEBIAN/md5sums"

dpkg-deb --root-owner-group --build "$stage" "sonda_${ver}_${arch}.deb"

# Check the package for policy violations.
lintian --tag-display-limit 0 "sonda_${ver}_${arch}.deb"
