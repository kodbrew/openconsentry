# The document reader's JavaScript bridge is called by name from the page.
-keepclassmembers class com.kodbrew.openconsentry.android.** {
    @android.webkit.JavascriptInterface <methods>;
}
