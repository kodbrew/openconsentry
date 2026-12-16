// swift-tools-version:5.9
import PackageDescription

let package = Package(
    name: "OpenConsentry",
    platforms: [.iOS(.v15), .macOS(.v12)],
    products: [
        .library(name: "OpenConsentry", targets: ["OpenConsentry"]),
    ],
    targets: [
        .target(name: "OpenConsentry"),
        .testTarget(name: "OpenConsentryTests", dependencies: ["OpenConsentry"]),
    ]
)
