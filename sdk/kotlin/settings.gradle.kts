pluginManagement {
    repositories {
        google {
            content {
                includeGroupByRegex("com\\.android.*")
                includeGroupByRegex("com\\.google.*")
                includeGroupByRegex("androidx.*")
            }
        }
        gradlePluginPortal()
        mavenCentral()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google {
            content {
                includeGroupByRegex("com\\.android.*")
                includeGroupByRegex("com\\.google.*")
                includeGroupByRegex("androidx.*")
            }
        }
        mavenCentral()
    }
}

rootProject.name = "openconsentry"

// The root project is the JVM core (com.kodbrew:openconsentry). The Android
// module (com.kodbrew:openconsentry-android) needs an Android SDK, so it is
// part of the build only when one is found: ANDROID_HOME, ANDROID_SDK_ROOT or
// sdk.dir in local.properties. -Popenconsentry.jvmOnly=true leaves it out even
// then, for a build of the core alone.
fun androidSdk(): String? {
    System.getenv("ANDROID_HOME")?.takeIf { it.isNotBlank() }?.let { return it }
    System.getenv("ANDROID_SDK_ROOT")?.takeIf { it.isNotBlank() }?.let { return it }
    val local = file("local.properties")
    if (!local.isFile) return null
    val props = java.util.Properties()
    local.inputStream().use { props.load(it) }
    return props.getProperty("sdk.dir")
}

val jvmOnly = providers.gradleProperty("openconsentry.jvmOnly").orNull == "true"
val sdk = androidSdk()
if (!jvmOnly && sdk != null && file(sdk).isDirectory) {
    include(":android")
    // AGP goes on the root project's classpath, next to the Kotlin plugin the
    // core applies: the Kotlin plugin has to see AGP's classes, which it cannot
    // when AGP is loaded only by the subproject.
    //
    // The core itself gets two checks here, so its build file stays the same:
    // - Android lint, which the Android module's lint (checkDependencies) runs
    //   over the core's code too;
    // - Animal Sniffer against the Android API 24 signature (minSdk of the
    //   Android module), which fails the build when the core calls a JVM API
    //   that Android 7.0 lacks, such as java.time. Lint does not check API
    //   levels in a plain JVM module.
    gradle.rootProject {
        buildscript {
            repositories {
                google {
                    content {
                        includeGroupByRegex("com\\.android.*")
                        includeGroupByRegex("com\\.google.*")
                        includeGroupByRegex("androidx.*")
                    }
                }
                mavenCentral()
            }
            dependencies {
                classpath("com.android.tools.build:gradle:9.5.3")
                classpath("ru.vyarus:gradle-animalsniffer-plugin:2.0.1")
            }
        }
        pluginManager.withPlugin("org.jetbrains.kotlin.jvm") {
            pluginManager.apply("com.android.lint")
            pluginManager.apply("ru.vyarus.animalsniffer")
            dependencies.add("signature", "com.toasttab.android:gummy-bears-api-24:0.16.0@signature")
            // Only the library runs on Android; the tests use the JDK's HTTP server.
            tasks.matching { it.name == "animalsnifferTest" }.configureEach { enabled = false }
        }
    }
}
