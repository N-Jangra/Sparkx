# SparkX Android APK

Build and install the SparkX Android app, which runs the Go server inside an Android WebView.

## Requirements

- Go 1.26 or newer
- JDK 17
- Android SDK command-line tools
- Android platform 35 and Build Tools 35.0.0
- Android NDK 27.2.12479018
- `adb`
- USB-debuggable Android device or emulator

## Install dependencies

On Ubuntu/Debian:

```bash
sudo apt update
sudo apt install -y curl unzip openjdk-17-jdk adb
```

Install Go 1.26 or newer using the official Go installer. Verify:

```bash
java -version
go version
adb version
```

## Configure Android SDK

Install Android Studio and its SDK, or install the Android command-line tools manually. Configure the SDK location:

```bash
export ANDROID_HOME="$HOME/Android/Sdk"
export ANDROID_SDK_ROOT="$ANDROID_HOME"
export PATH="$ANDROID_HOME/cmdline-tools/latest/bin:$ANDROID_HOME/platform-tools:$ANDROID_HOME/emulator:$PATH"
```

Add these exports to `~/.bashrc` to keep them after restarting the terminal, then run `source ~/.bashrc`.

Install SDK components:

```bash
yes | sdkmanager --licenses
sdkmanager \
  "platform-tools" \
  "platforms;android-35" \
  "build-tools;35.0.0" \
  "ndk;27.2.12479018"
```

Set the NDK path:

```bash
export ANDROID_NDK_HOME="$ANDROID_HOME/ndk/27.2.12479018"
```

Check the paths:

```bash
ls "$ANDROID_HOME/platform-tools/adb"
ls "$ANDROID_NDK_HOME"
```

## Install and initialize gomobile

```bash
cd ~/giti/Sparkx
export PATH="$(go env GOPATH)/bin:$PATH"
go install golang.org/x/mobile/cmd/gomobile@latest
gomobile init
which gomobile
gomobile version
```

If `gomobile` is not found, run:

```bash
export PATH="$(go env GOPATH)/bin:$PATH"
```

## Quick build

Once the SDK and gomobile are set up, this does both steps below:

```bash
make apk              # android/app/build/outputs/apk/debug/app-debug.apk
make package-android  # also copies it to dist/
```

## Generate the AAR

```bash
cd ~/giti/Sparkx
mkdir -p android/app/libs

gomobile bind \
  -target=android/arm64,android/arm \
  -androidapi 24 \
  -javapkg=com.estra.sparkx.mobile \
  -o android/app/libs/sparkx.aar \
  ./mobile
```

This creates `android/app/libs/sparkx.aar`.

## Build the APK

Use the included Gradle wrapper, not Ubuntu’s old system Gradle:

```bash
cd ~/giti/Sparkx/android
./gradlew clean assembleDebug
```

APK output:

```text
app/build/outputs/apk/debug/app-debug.apk
```

## Install with ADB

Enable Developer options and USB debugging, connect the phone, unlock it, and accept the authorization prompt.

```bash
adb devices
cd ~/giti/Sparkx/android
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

Launch SparkX from the Android app launcher.

## Rebuild after code changes

Regenerate the AAR whenever Go or `mobile/` code changes:

```bash
cd ~/giti/Sparkx

gomobile bind \
  -target=android/arm64,android/arm \
  -androidapi 24 \
  -javapkg=com.estra.sparkx.mobile \
  -o android/app/libs/sparkx.aar \
  ./mobile

cd android
./gradlew clean assembleDebug
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

## Troubleshooting

`gomobile: command not found`:

```bash
export PATH="$(go env GOPATH)/bin:$PATH"
```

Mobile dependency/tool error:

```bash
cd ~/giti/Sparkx
go get -tool golang.org/x/mobile/cmd/gobind
go mod tidy
gomobile init
```

SDK not found:

```bash
echo "$ANDROID_HOME"
ls "$ANDROID_HOME/platform-tools"
```

Unsupported NDK API:

```bash
export ANDROID_NDK_HOME="$HOME/Android/Sdk/ndk/27.2.12479018"
gomobile bind -target=android/arm64,android/arm -androidapi 24 -javapkg=com.estra.sparkx.mobile -o android/app/libs/sparkx.aar ./mobile
```

ADB cannot see the device:

```bash
adb kill-server
adb start-server
adb devices
```

Unlock the device and accept the USB debugging prompt. Wireless ADB must be paired first in Android’s Wireless debugging settings.

For cross-device transfers, both SparkX instances must be running on the same reachable network, Wi-Fi must be enabled, and both WebSocket pages must remain open. Confirm that each device appears in the other device’s peer list before testing a small file.
