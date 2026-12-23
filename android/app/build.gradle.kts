plugins {
    id("com.android.application")
    kotlin("android")
}

android {
    namespace = "com.estra.sparkx"
    compileSdk = 35
    defaultConfig { applicationId = "com.estra.sparkx"; minSdk = 24; targetSdk = 35; versionCode = 4; versionName = "0.4.0" }
    // Compress the Go library inside the APK; Android unpacks it on install.
    packaging { jniLibs { useLegacyPackaging = true } }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
}

dependencies {
    implementation(files("libs/sparkx.aar"))
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.appcompat:appcompat:1.7.0")
    implementation("androidx.documentfile:documentfile:1.0.1")
}
