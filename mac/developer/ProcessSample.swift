import Darwin

struct ProcessSample {
    let pid: pid_t
    let clock: UInt64
    let cpu: UInt64
    let resident: UInt64

    static func read(_ pid: pid_t?) -> Self? {
        guard let pid else { return nil }
        var usage = rusage_info_v4()
        let result = withUnsafeMutablePointer(to: &usage) {
            $0.withMemoryRebound(to: rusage_info_t?.self, capacity: 1) {
                proc_pid_rusage(pid, RUSAGE_INFO_V4, $0)
            }
        }
        guard result == 0 else { return nil }
        return Self(
            pid: pid, clock: mach_absolute_time(),
            cpu: usage.ri_user_time + usage.ri_system_time, resident: usage.ri_resident_size)
    }

    // Both counters use Mach ticks. One fully busy core is 100%.
    func percent(since prior: Self?) -> Double? {
        guard let prior, prior.pid == pid, clock > prior.clock, cpu >= prior.cpu else { return nil }
        return 100 * Double(cpu - prior.cpu) / Double(clock - prior.clock)
    }
}
