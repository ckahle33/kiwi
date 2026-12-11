// kiwi-events prints today's calendar events, one per line, tab separated:
// year month day hour minute title allDay(0|1)
// It uses EventKit, which expands recurring events and is much faster than scripting Calendar.app.
// Exit codes: 0 ok, 2 not authorized, 3 timed out waiting for the permission dialog.
import EventKit
import Foundation

func fail(_ code: Int32, _ message: String) -> Never {
    FileHandle.standardError.write((message + "\n").data(using: .utf8)!)
    exit(code)
}

let store = EKEventStore()
let sem = DispatchSemaphore(value: 0)
var granted = false
store.requestFullAccessToEvents { ok, _ in
    granted = ok
    sem.signal()
}
if sem.wait(timeout: .now() + 60) == .timedOut {
    fail(3, "timed out waiting for the Calendar permission dialog")
}
guard granted else { fail(2, "NOT_AUTHORIZED: Calendar access was refused") }

let cal = Calendar.current
let start = cal.startOfDay(for: Date())
// Optional first argument: how many days to look ahead (default 1 = today only).
let days = CommandLine.arguments.count > 1 ? (Int(CommandLine.arguments[1]) ?? 1) : 1
let end = cal.date(byAdding: .day, value: days, to: start)!
let predicate = store.predicateForEvents(withStart: start, end: end, calendars: nil)
for e in store.events(matching: predicate).sorted(by: { $0.startDate < $1.startDate }) {
    if e.status == .canceled { continue }
    if let me = e.attendees?.first(where: { $0.isCurrentUser }), me.participantStatus == .declined { continue }
    let c = cal.dateComponents([.year, .month, .day, .hour, .minute], from: e.startDate)
    let title = (e.title ?? "(no title)").replacingOccurrences(of: "\t", with: " ").replacingOccurrences(of: "\n", with: " ")
    print("\(c.year!)\t\(c.month!)\t\(c.day!)\t\(c.hour!)\t\(c.minute!)\t\(title)\t\(e.isAllDay ? 1 : 0)")
}
