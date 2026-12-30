import Foundation

#if DEMO
    struct DemoEngine: Engine {
        let processID: pid_t? = nil
        func load(_ request: Request, progress: LoadProgress?) async throws -> Page {
            guard isBundledPage(request.url) else { throw URLError(.unsupportedURL) }
            return .text("Hello from the Swift demo")
        }
        func stopLoading() {}
        func close() {}
    }
#endif
