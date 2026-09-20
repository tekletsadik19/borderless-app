// swift-tools-version:5.9
import PackageDescription

let package = Package(
    name: "BorderlessUI",
    defaultLocalization: "en",
    platforms: [.iOS(.v17)],
    products: [.library(name: "BorderlessUI", targets: ["BorderlessUI"])],
    targets: [
        .target(name: "BorderlessUI", resources: [.process("Resources")]),
    ]
)
