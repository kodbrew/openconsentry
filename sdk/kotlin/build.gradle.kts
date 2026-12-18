import com.vanniktech.maven.publish.JavadocJar
import com.vanniktech.maven.publish.KotlinJvm
import com.vanniktech.maven.publish.SourcesJar
import org.jetbrains.kotlin.gradle.dsl.JvmTarget
import org.jetbrains.kotlin.gradle.dsl.KotlinVersion

plugins {
    kotlin("jvm") version "2.4.21"
    kotlin("plugin.serialization") version "2.4.21"
    id("org.jetbrains.dokka") version "2.3.0"
    id("com.vanniktech.maven.publish") version "0.37.0"
}

group = "com.kodbrew"
version = "0.1.0"

dependencies {
    // 1.9 is built for Kotlin 2.2 (1.13 for 2.4), so apps on Kotlin 2.1 can use the SDK.
    api("org.jetbrains.kotlinx:kotlinx-serialization-json:1.9.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-core:1.11.0")

    testImplementation(platform("org.junit:junit-bom:5.14.4"))
    testImplementation("org.junit.jupiter:junit-jupiter")
    testRuntimeOnly("org.junit.platform:junit-platform-launcher")
}

// Java 11 bytecode and the Java 11 API only, so the library also runs on Android.
java {
    sourceCompatibility = JavaVersion.VERSION_11
    targetCompatibility = JavaVersion.VERSION_11
}

// Built with a newer compiler, but for Kotlin 2.2 and its standard library, the
// level of kotlinx-coroutines 1.11 and kotlinx-serialization 1.9: an app needs
// Kotlin 2.1 or newer, which reads metadata one version ahead.
kotlin {
    explicitApi()
    coreLibrariesVersion = "2.2.20"
    compilerOptions {
        jvmTarget.set(JvmTarget.JVM_11)
        apiVersion.set(KotlinVersion.KOTLIN_2_2)
        languageVersion.set(KotlinVersion.KOTLIN_2_2)
        freeCompilerArgs.add("-Xjdk-release=11")
    }
}

tasks.withType<JavaCompile>().configureEach {
    options.release.set(11)
}

tasks.test {
    useJUnitPlatform()
    // The User-Agent's version must match the published one.
    systemProperty("openconsentry.version", version.toString())
    // The live-server test runs only when OC_E2E_URL and OC_E2E_KEY are set.
    listOf("OC_E2E_URL", "OC_E2E_KEY", "OC_E2E_GATE", "OC_E2E_CLICKWRAP_GATE").forEach { name ->
        System.getenv(name)?.let { environment(name, it) }
    }
}

// Maven Central publishing, prepared but run only by a release workflow.
// Credentials and the signing key come from ORG_GRADLE_PROJECT_* environment
// variables: mavenCentralUsername, mavenCentralPassword, signingInMemoryKey,
// signingInMemoryKeyId and signingInMemoryKeyPassword.
mavenPublishing {
    configure(
        KotlinJvm(
            javadocJar = JavadocJar.Dokka("dokkaGeneratePublicationHtml"),
            sourcesJar = SourcesJar.Sources(),
        ),
    )
    publishToMavenCentral()
    if (providers.gradleProperty("signingInMemoryKey").isPresent) {
        signAllPublications()
    }
    coordinates("com.kodbrew", "openconsentry", version.toString())
    pom {
        name.set("OpenConsentry")
        description.set("Kotlin and Java client for OpenConsentry, the self-hosted consent and legal-document service.")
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
