# Drives the shipped binary's sandbox-exec helper with the real Typst in the distroless image.
# Usage: image-proof.sh <image> <windows path of the root folder>
export MSYS_NO_PATHCONV=1
image=$1 root=$2
helper() { # mem-mb, typst args...
	mem=$1; shift
	docker run --rm -v "$root:/work" --entrypoint /usr/local/bin/chitragupta "$image" sandbox-exec \
		--memory-bytes $((mem << 20)) --cpu-seconds 12 --file-bytes 20971520 --proxy http://127.0.0.1:9 -- "$@" 2>&1
	echo "exit=$?"
}
compile() { # main file, output
	helper 512 compile --root /work --ignore-system-fonts --font-path /usr/share/chitragupta/fonts \
		--package-path /tmp/packages --package-cache-path /tmp/cache --jobs 2 --creation-timestamp 1786000000 /work/$1 /work/$2
}
echo '== version'; helper 512 --version
echo '== saved resume, first compile'; compile main.typ first.pdf
sleep 2
echo '== saved resume, second compile'; compile main.typ second.pdf
echo '== heavy fixture'; compile heavy.typ heavy.pdf
echo '== invalid template'; compile invalid.typ invalid.pdf
echo '== package import'; compile preview-import.typ package.pdf
echo '== Typst not on PATH'
docker run --rm -e PATH=/nowhere --entrypoint /usr/local/bin/chitragupta "$image" sandbox-exec \
	--memory-bytes 1 --cpu-seconds 1 --file-bytes 1 --proxy p -- --version 2>&1; echo "exit=$?"
echo '== server startup'
docker rm -f chit28-proof >/dev/null 2>&1
docker run -d --name chit28-proof -e APP_BASE_URL=http://localhost -e ADMIN_USERNAME=proofadmin -e ADMIN_PASSWORD=proof-password-123456 "$image" >/dev/null
sleep 3; docker logs chit28-proof 2>&1 | grep -E 'renderer|rendering|listening'
docker rm -f chit28-proof >/dev/null
