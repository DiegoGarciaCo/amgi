//
//  TogetherPush.swift
//  RootFeature
//
//  Push notifications for study groups. The app target installs this with
//  `@UIApplicationDelegateAdaptor`; the token goes to the Together server once
//  someone is signed in. Also flushes the review outbox when the app goes to
//  the background, with today's remaining-due count.
//

import AnkiKit
import AnkiServices
import Dependencies
import GroupsFeature
import TogetherKit
public import UIKit
import UserNotifications

@MainActor
public final class TogetherAppDelegate: NSObject, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    public func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil
    ) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        // Registering is silent; the permission prompt comes from Together settings.
        // A free Apple ID cannot provision aps-environment, so skip it there.
        #if !AMGI_FREE_TIER
        application.registerForRemoteNotifications()
        #endif
        NotificationCenter.default.addObserver(
            forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main
        ) { _ in
            Task { await Self.flushOutbox() }
        }
        return true
    }

    public func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        let token = deviceToken.map { String(format: "%02x", $0) }.joined()
        #if DEBUG
        let sandbox = true   // Xcode builds talk to the APNs sandbox
        #else
        let sandbox = false  // TestFlight and App Store
        #endif
        TogetherSession.shared.pendingDeviceToken = (token, sandbox)
        Task { await TogetherSession.shared.registerDeviceIfNeeded() }
    }

    public func application(_ application: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: any Error) {
        // Simulator without push support, or no aps-environment entitlement: groups still work without push.
    }

    /// Show group pushes while the app is open too.
    public nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, willPresent notification: UNNotification
    ) async -> UNNotificationPresentationOptions {
        [.banner, .sound]
    }

    private static func flushOutbox() async {
        guard TogetherSettings.isSignedIn else { return }
        @Dependency(\.decksService) var decks
        let remaining = try? await Task.detached(priority: .utility) {
            try decks.fetchTree().reduce(0) { $0 + $1.counts.learnCount + $1.counts.reviewCount }
        }.value
        await ReviewOutbox.shared.flush(remainingDue: remaining)
    }
}
