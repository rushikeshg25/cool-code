plugins {
    id("com.android.application") version "9.5.0"
    id("org.jetbrains.kotlin.plugin.compose") version "2.4.21"
}
android {
    namespace = "dev.coolcode.mobile"
    compileSdk { version = release(37) }
    defaultConfig {
        applicationId = "dev.coolcode.mobile.dev"
        minSdk = 30
        targetSdk = 36
        versionCode = 2
        versionName = "0.1.1"
        testInstrumentationRunner = "dev.coolcode.mobile.DeviceCheck"
    }
    buildFeatures { compose = true }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    signingConfigs {
        System.getenv("COOL_MOBILE_KEYSTORE")?.let { fileName ->
            create("distribution") {
                storeFile = file(fileName)
                storePassword = System.getenv("COOL_MOBILE_PASSWORD")
                keyAlias = "mobile"
                keyPassword = storePassword
            }
        }
    }
    buildTypes {
        debug { applicationIdSuffix = ".debug" }
        release { signingConfig = signingConfigs.findByName("distribution") }
    }
}
dependencies {
    implementation(platform("androidx.compose:compose-bom:2026.09.00"))
    implementation("androidx.activity:activity-compose:1.13.0")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.compose.ui:ui")
    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")
    implementation("io.noties.markwon:core:4.6.2")
}
