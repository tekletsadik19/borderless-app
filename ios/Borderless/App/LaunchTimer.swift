import Darwin
import Foundation

/// Reports how long the app took from process start to a given stage, when
/// launched with `-LOG_LAUNCH_TIME`. Costs nothing otherwise.
enum LaunchTimer {
    private static let enabled = ProcessInfo.processInfo.arguments.contains("-LOG_LAUNCH_TIME")

    static func report(_ stage: String) {
        guard enabled else { return }
        print("LAUNCH_TIMER \(stage) \(Int(sinceProcessStart() * 1000)) ms")
    }

    private static func sinceProcessStart() -> TimeInterval {
        var info = kinfo_proc()
        var size = MemoryLayout<kinfo_proc>.stride
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, getpid()]
        guard sysctl(&mib, UInt32(mib.count), &info, &size, nil, 0) == 0 else { return 0 }
        let start = info.kp_proc.p_un.__p_starttime
        let startDate = Date(timeIntervalSince1970: TimeInterval(start.tv_sec) + TimeInterval(start.tv_usec) / 1_000_000)
        return Date().timeIntervalSince(startDate)
    }
}
