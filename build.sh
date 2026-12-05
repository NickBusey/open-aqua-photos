#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
: "${JAVA_HOME:?Set JAVA_HOME to a JDK 17 installation.}"
: "${ANDROID_JAR:?Set ANDROID_JAR to the Android SDK platform android.jar.}"
: "${ANDROID_BUILD_TOOLS:?Set ANDROID_BUILD_TOOLS to the Android SDK build-tools directory.}"
: "${AQUA_KEYSTORE:?Set AQUA_KEYSTORE to the signing keystore path.}"
: "${AQUA_KEY_PASS_FILE:?Set AQUA_KEY_PASS_FILE to the file holding the keystore password.}"

tools=$ANDROID_BUILD_TOOLS
export PATH="$JAVA_HOME/bin:$PATH"
mkdir -p build
tmp=$(mktemp -d "$PWD/build/compile.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT

"$tools/aapt2" compile --dir res -o "$tmp/resources.zip"
"$tools/aapt2" link -I "$ANDROID_JAR" --manifest AndroidManifest.xml \
    --java "$tmp/generated" -o "$tmp/resources.apk" "$tmp/resources.zip"

mkdir -p "$tmp/classes" "$tmp/dex"
find src "$tmp/generated" -name '*.java' -print0 | xargs -0 "$JAVA_HOME/bin/javac" --release 8 \
    -classpath "$ANDROID_JAR" -d "$tmp/classes"
"$JAVA_HOME/bin/jar" cf "$tmp/classes.jar" -C "$tmp/classes" .
"$tools/d8" --min-api 25 --lib "$ANDROID_JAR" --output "$tmp/dex" "$tmp/classes.jar"
(cd "$tmp/dex" && zip -q -j "$tmp/resources.apk" classes.dex)
"$tools/zipalign" -f 4 "$tmp/resources.apk" "$tmp/aligned.apk"
"$tools/apksigner" sign --ks "$AQUA_KEYSTORE" --ks-key-alias aqua-photos \
    --ks-pass "file:$AQUA_KEY_PASS_FILE" --out "$tmp/signed.apk" "$tmp/aligned.apk"
"$tools/apksigner" verify --min-sdk-version 25 "$tmp/signed.apk"
mv -f "$tmp/signed.apk" build/aqua-photos.apk
printf 'Built %s/build/aqua-photos.apk\n' "$PWD"
