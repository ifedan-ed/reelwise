import SwiftUI
import UIKit
import MovieNightKit

@main
struct MovieNightApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var model = AppModel()

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(model)
                .onAppear { delegate.model = model }
        }
    }
}

/// The app delegate: which way the screen may turn (portrait for the app,
/// landscape for the player), and the notifications' device token.
final class AppDelegate: NSObject, UIApplicationDelegate {
    weak var model: AppModel?
    /// Set by the player while it shows.
    static var orientations: UIInterfaceOrientationMask = .portrait

    func application(_ application: UIApplication, didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        ErrorReporter.shared.install()
        PushRegistrar.shared.install()
        return true
    }

    /// A part of a film being saved arrived while the app wasn't running.
    func application(_ application: UIApplication, handleEventsForBackgroundURLSession identifier: String, completionHandler: @escaping () -> Void) {
        guard identifier == SavedFilms.sessionId else { completionHandler(); return }
        SavedFilms.shared.background(completionHandler)
    }

    func application(_ application: UIApplication, supportedInterfaceOrientationsFor window: UIWindow?) -> UIInterfaceOrientationMask {
        // An iPad turns any way, as iPad apps do, and so does the open
        // screen of an iPhone Duo.
        UIDevice.current.userInterfaceIdiom == .pad || Orientation.isOpen(window) ? .all : AppDelegate.orientations
    }

    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        PushRegistrar.shared.gotToken(deviceToken)
    }

    func application(_ application: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: Error) {
        PushRegistrar.shared.failed(error)
    }
}
