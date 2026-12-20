import com.vanniktech.maven.publish.AndroidSingleVariantLibrary
import com.vanniktech.maven.publish.JavadocJar
import com.vanniktech.maven.publish.SourcesJar
import org.jetbrains.kotlin.gradle.dsl.JvmTarget
import org.jetbrains.kotlin.gradle.dsl.KotlinVersion

// AGP 9 compiles Kotlin itself (built-in Kotlin), with the Kotlin Gradle
// plugin the root project already puts on the classpath (2.4.21). The AGP
// version (9.5.3) is set in settings.gradle.kts, which puts AGP on the root
// classpath too.
plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.plugin.compose") version "2.4.21"
    id("org.jetbrains.dokka")
    id("com.vanniktech.maven.publish")
}

group = "com.kodbrew"
version = "0.2.0"

android {
    namespace = "com.kodbrew.openconsentry.android"
    compileSdk = 36

    defaultConfig {
        // Android 7.0. Compose 1.11 itself needs 23; 24 is what Compose 1.13
        // and later need, so a later Compose update does not raise it. The core
        // is checked against API 24 by Animal Sniffer (see settings.gradle.kts).
        minSdk = 24
        consumerProguardFiles("consumer-rules.pro")
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    }

    buildFeatures {
        compose = true
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_11
        targetCompatibility = JavaVersion.VERSION_11
    }

    testOptions {
        unitTests.isReturnDefaultValues = true
    }

    lint {
        // Also lint the core module's code, so a JVM API that Android lacks on
        // minSdk (NewApi) fails this build.
        checkDependencies = true
        lintConfig = rootProject.file("lint.xml")
        abortOnError = true
        warningsAsErrors = false
    }
}

dokka {
    moduleName.set("openconsentry-android")
}

// For Kotlin 2.2, like the core: apps need Kotlin 2.1 or newer.
kotlin {
    explicitApi()
    coreLibrariesVersion = "2.2.20"
    compilerOptions {
        jvmTarget.set(JvmTarget.JVM_11)
        apiVersion.set(KotlinVersion.KOTLIN_2_2)
        languageVersion.set(KotlinVersion.KOTLIN_2_2)
    }
}

dependencies {
    api(project(":"))
    // Compose 1.11 (BOM 2026.06.01) and lifecycle 2.10 are the newest that
    // build with compileSdk 36; later ones make every app compile against 37.
    api(platform("androidx.compose:compose-bom:2026.06.01"))
    api("androidx.compose.runtime:runtime")
    api("androidx.compose.ui:ui")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:2.10.0")
    // The reader's system bar icons (WindowCompat). Compose already brings 1.16.0 at run time.
    implementation("androidx.core:core:1.16.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.11.0")

    testImplementation("junit:junit:4.13.2")
    testImplementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.11.0")

    // Device tests (connectedDebugAndroidTest): the gate and the reader with a real WebView.
    androidTestImplementation(platform("androidx.compose:compose-bom:2026.06.01"))
    androidTestImplementation("androidx.compose.ui:ui-test-junit4")
    androidTestImplementation("androidx.test:runner:1.7.0")
    androidTestImplementation("androidx.test.ext:junit:1.3.0")
    debugImplementation("androidx.compose.ui:ui-test-manifest")
}

// Maven Central publishing, like the core: prepared but run only by a release
// workflow, with credentials and the signing key from ORG_GRADLE_PROJECT_*
// environment variables.
mavenPublishing {
    configure(
        AndroidSingleVariantLibrary(
            javadocJar = JavadocJar.Dokka("dokkaGeneratePublicationHtml"),
            sourcesJar = SourcesJar.Sources(),
            variant = "release",
        ),
    )
    publishToMavenCentral()
    if (providers.gradleProperty("signingInMemoryKey").isPresent) {
        signAllPublications()
    }
    coordinates("com.kodbrew", "openconsentry-android", version.toString())
    pom {
        name.set("OpenConsentry for Android")
        description.set("Jetpack Compose consent gate for OpenConsentry, the self-hosted consent and legal-document service.")
        inceptionYear.set("2026")
        url.set("https://kodbrew.github.io/openconsentry/")
        licenses {
            license {
                name.set("Apache-2.0")
                url.set("https://www.apache.org/licenses/LICENSE-2.0.txt")
                distribution.set("repo")
            }
        }
        developers {
            developer {
                id.set("kodbrew")
                name.set("Kodbrew")
                url.set("https://github.com/kodbrew")
            }
        }
        scm {
            url.set("https://github.com/kodbrew/openconsentry")
            connection.set("scm:git:https://github.com/kodbrew/openconsentry.git")
            developerConnection.set("scm:git:ssh://git@github.com/kodbrew/openconsentry.git")
        }
    }
}
