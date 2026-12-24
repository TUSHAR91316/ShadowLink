import Flutter
import UIKit
import Mobile

@main
@objc class AppDelegate: FlutterAppDelegate {

    // MARK: - Constants
    // Must match kDaemonChannel, kMethodStart/Stop, kArgPort, kDefaultSOCKSPort
    // in lib/config/app_config.dart.
    private enum Channel {
        static let name        = "com.shadowlink/daemon"
        static let methodStart = "start"
        static let methodStop  = "stop"
        static let methodStats = "stats"
        static let argPort     = "port"
        static let defaultPort: Int64 = 1080
    }

    // MARK: - State
    // gomobile prefixes exported symbols with the Go package name ("mobile" ->
    // "Mobile"), so Go's MobileNode is exposed to Swift as MobileMobileNode.
    private var daemon: MobileMobileNode?
    /// Serial queue for engine calls: keeps start/stop ordered and off the main thread.
    private let engineQueue = DispatchQueue(label: "com.shadowlink.engine")

    // MARK: - App Lifecycle

    override func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
    ) -> Bool {
        let controller = window?.rootViewController as! FlutterViewController
        let channel = FlutterMethodChannel(
            name: Channel.name,
            binaryMessenger: controller.binaryMessenger
        )

        channel.setMethodCallHandler { [weak self] call, result in
            guard let self = self else { return }
            switch call.method {
            case Channel.methodStart:
                let args = call.arguments as? [String: Any]
                let port = (args?[Channel.argPort] as? Int).map { Int64($0) } ?? Channel.defaultPort
                // DHT bootstrap can take 10+ seconds; never block the main thread.
                self.engineQueue.async {
                    var startError: Error?
                    if self.daemon == nil {
                        var error: NSError?
                        let node = MobileStartEntryNode(port, &error)
                        if let error = error {
                            startError = error
                        } else {
                            self.daemon = node
                        }
                    }
                    DispatchQueue.main.async {
                        if let startError = startError {
                            result(FlutterError(
                                code: "DAEMON_ERROR",
                                message: startError.localizedDescription,
                                details: nil
                            ))
                        } else {
                            result(true)
                        }
                    }
                }

            case Channel.methodStop:
                self.engineQueue.async {
                    self.daemon?.stop()
                    self.daemon = nil
                    DispatchQueue.main.async { result(true) }
                }

            case Channel.methodStats:
                result(self.daemon?.statsJSON())

            default:
                result(FlutterMethodNotImplemented)
            }
        }

        GeneratedPluginRegistrant.register(with: self)
        return super.application(application, didFinishLaunchingWithOptions: launchOptions)
    }
}
