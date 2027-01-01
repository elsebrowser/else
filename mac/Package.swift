// swift-tools-version: 6.0
import PackageDescription

// CodeQL autobuild uses SwiftPM. Make still builds and signs the app bundle.
let package = Package(
    name: "Else",
    platforms: [.macOS(.v15)],
    targets: [
        .executableTarget(
            name: "ElseBrowser",
            dependencies: ["ElseShared"],
            path: ".",
            exclude: [
                "Makefile", "README.md", "Sources.mk",
                "app/App.entitlements", "app/Else.icns", "app/Info.plist",
                "engine-service", "media", "scripts", "shared", "test", "worker-service",
            ]
        ),
        .target(
            name: "ElseShared",
            path: "shared",
            exclude: ["Helper.entitlements"]
        ),
        .executableTarget(
            name: "EngineService",
            dependencies: ["ElseShared", "WorkerIPC"],
            path: "engine-service",
            exclude: ["Info.plist", "Service.entitlements"]
        ),
        .executableTarget(
            name: "WorkerService",
            dependencies: ["ElseShared", "WorkerIPC"],
            path: "worker-service",
            exclude: ["Info.plist", "Service.entitlements", "Workers.c"]
        ),
        .target(
            name: "WorkerIPC",
            path: "worker-service",
            sources: ["Workers.c"],
            publicHeadersPath: "."
        ),
        .executableTarget(
            name: "ElseMedia",
            path: "media",
            exclude: ["Info.plist", "Media.entitlements"]
        ),
        .executableTarget(
            name: "QuitApp",
            path: "scripts",
            exclude: ["build-info.sh", "build-swift.sh", "github-release.sh", "release.sh"]
        ),
    ]
)
