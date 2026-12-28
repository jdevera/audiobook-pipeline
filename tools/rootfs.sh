#!/bin/sh
set -eu

root=/rootfs
docs=/usr/share/doc/abp
for version_file in "$docs"/*/version; do
  test -s "$version_file"
  program=${version_file%/version}
  printf '%s\t%s\n' "${program##*/}" "$(cat "$version_file")"
  test -s "$program/COPYING" || test -s "$program/COPYING.LGPLv2.1" || test -s "$program/LICENSE"
done > "$docs/programs.tsv"
mkdir -p "$root"/bin "$root"/etc "$root"/tmp "$root"/state "$root"/work
chmod 1777 "$root/tmp"
chown 10001:10001 "$root/state" "$root/work"
printf 'root:x:0:0:root:/root:/bin/sh\nabp:x:10001:10001:abp:/state:/bin/sh\n' > "$root/etc/passwd"
printf 'root:x:0:\nabp:x:10001:\n' > "$root/etc/group"
cp /bin/busybox "$root/bin/busybox"
for applet in $(/bin/busybox --list); do
  if [ "$applet" != busybox ]; then ln -s busybox "$root/bin/$applet"; fi
done
cp -a --parents /usr/local/bin /opt/abp/hooks "$docs" /usr/bin/AtomicParsley /etc/ssl/certs/ca-certificates.crt "$root"

# Keep the loader's paths, including the architecture-specific interpreter.
export LD_LIBRARY_PATH=/usr/local/lib
ldd /usr/local/bin/ffmpeg /usr/local/bin/ffprobe /usr/local/bin/mp4chaps /usr/local/bin/parakeet-cli /usr/bin/AtomicParsley > /tmp/linked
if grep 'not found' /tmp/linked; then exit 1; fi
awk '$2 == "=>" && $3 ~ /^\// {print $3} $1 ~ /^\// && $1 !~ /:$/ {print $1}' /tmp/linked | sort -u > /tmp/libs
printf '%s\n' atomicparsley busybox-static ca-certificates > /tmp/packages
while read -r lib; do
  cp -L --parents "$lib" "$root"
  case "$lib" in
    /usr/local/lib/*) continue ;;
  esac
  owner=$(dpkg-query -S "$(readlink -f "$lib")")
  echo "${owner%%:*}" >> /tmp/packages
done < /tmp/libs

# Only record Debian packages represented in the root filesystem.
sort -u /tmp/packages > /tmp/installed
while read -r package; do
  test -s "/usr/share/doc/$package/copyright"
  cp -L --parents "/usr/share/doc/$package/copyright" "$root"
done < /tmp/installed
# These placeholders belong to dpkg-query.
# shellcheck disable=SC2016
xargs -a /tmp/installed dpkg-query -W -f='${binary:Package}\t${Version}\t${source:Package}\t${source:Version}\n' > "$root$docs/debian.tsv"
cp -a --parents /usr/share/common-licenses "$root"
printf 'Corresponding sources: ghcr.io/jdevera/abp:%s-sources\n' "$VERSION" > "$root$docs/SOURCES"
