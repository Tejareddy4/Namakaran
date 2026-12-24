#!/usr/bin/env bash
# Tests Namakaran, then builds the app, the installer and the portable zip into dist/.
# Needs Go, makensis (NSIS 3) and zip. The version comes from main.go.
set -euo pipefail
cd "$(dirname "$0")"

version=$(sed -n 's/^var version = "\(.*\)".*$/\1/p' main.go)
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "No version found in main.go"; exit 1; }

# The version, icon and description that Windows shows for the exe.
sed -i -E "s/\"[0-9]+\.[0-9]+\.[0-9]+(\.0)?\"/\"$version\1\"/g" winres/winres.json
go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.json --arch amd64

go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...
go test ./...

rm -rf dist
mkdir dist
# No version control stamp, so the same source always gives the same file.
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-s -w -H=windowsgui" -o dist/Namakaran.exe .

mkdir dist/Namakaran
cp dist/Namakaran.exe THIRD_PARTY.txt dist/Namakaran/
sed 's/\r$//; s/$/\r/' README.md > dist/Namakaran/README.txt
touch -d "@$(git log -1 --format=%ct 2>/dev/null || date +%s)" dist/Namakaran/* dist/Namakaran # so the same source gives the same installer and zip too
makensis -V2 -WX -DVERSION="$version" -DFILES="$PWD/dist/Namakaran" -DOUT="$PWD/dist/Namakaran-Setup.exe" installer/namakaran.nsi
(cd dist && TZ=UTC zip -qrX9 Namakaran-portable.zip Namakaran)
rm -r dist/Namakaran

(cd dist && sha256sum Namakaran-Setup.exe Namakaran-portable.zip > SHA256SUMS.txt)
echo "Namakaran $version"
ls -l dist | awk 'NR>1 {printf "%8.1f MB  %s\n", $5/1048576, $9}'
cat dist/SHA256SUMS.txt

echo "$version" > dist/version # read by the workflow
