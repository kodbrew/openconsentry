// swift-tools-version:5.10
import PackageDescription

let package = Package(
    name: "OpenConsentry",
    platforms: [.iOS(.v15), .macOS(.v12)],
    products: [
        .library(name: "OpenConsentry", targets: ["OpenConsentry"]),
        .library(name: "OpenConsentryUI", targets: ["OpenConsentryUI"]),
    ],
    targets: [
        .target(name: "OpenConsentry"),
        .target(name: "OpenConsentryUI", dependencies: ["OpenConsentry"]),
        .testTarget(name: "OpenConsentryTests", dependencies: ["OpenConsentry", "OpenConsentryUI"]),
    ]
)
